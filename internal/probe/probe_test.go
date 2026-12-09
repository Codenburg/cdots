package probe

import (
	"reflect"
	"testing"
)

type parseCase struct {
	name    string
	stdout  string
	stderr  string
	code    int
	want    map[string]bool
	wantErr string
}

func runParseCases(t *testing.T, parse func(stdout, stderr string, code int, names []string) (map[string]bool, error), names []string, tests []parseCase) {
	t.Helper()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parse(tt.stdout, tt.stderr, tt.code, names)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("parse() error = %v, want %q", err, tt.wantErr)
				}
				if got != nil {
					t.Fatalf("parse() = %v on error, want nil", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parse() unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("parse() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestQueryArgv(t *testing.T) {
	names := []string{"git", "flashrom"}
	tests := []struct {
		tool string
		want []string
	}{
		{tool: "pacman", want: []string{"pacman", "-T", "git", "flashrom"}},
		{tool: "rpm", want: []string{"rpm", "-q", "--queryformat", "%{NAME}\n", "git", "flashrom"}},
		{tool: "dpkg-query", want: []string{"dpkg-query", "-W", "--showformat=${Package}\t${db:Status-Status}\n", "git", "flashrom"}},
	}
	for _, tt := range tests {
		t.Run(tt.tool, func(t *testing.T) {
			if got := queryArgv(tt.tool, names); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("queryArgv() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParsePacman(t *testing.T) {
	names := []string{"git", "flashrom", "flatpak"}
	runParseCases(t, parsePacman, names, []parseCase{
		{name: "all installed: exit 0, no output", code: 0,
			want: map[string]bool{"git": true, "flashrom": true, "flatpak": true}},
		{name: "missing names one per line, exit 127", stdout: "flashrom\nflatpak\n", code: 127,
			want: map[string]bool{"git": true}},
		{name: "nothing installed", stdout: "git\nflashrom\nflatpak\n", code: 127,
			want: map[string]bool{}},
		{name: "a real failure is an error", stderr: "error: failed to initialize alpm library:\n(could not find or read directory: /var/lib/pacman/)\n", code: 1,
			wantErr: "pacman -T: exit status 1: error: failed to initialize alpm library:\n(could not find or read directory: /var/lib/pacman/)"},
	})
}

func TestParseRPM(t *testing.T) {
	names := []string{"git", "flashrom", "golang"}
	runParseCases(t, parseRPM, names, []parseCase{
		{name: "all installed: names printed, exit 0", stdout: "git\nflashrom\ngolang\n", code: 0,
			want: map[string]bool{"git": true, "flashrom": true, "golang": true}},
		{name: "missing names print 'not installed', exit is the count", stdout: "git\npackage flashrom is not installed\npackage golang is not installed\n", code: 2,
			want: map[string]bool{"git": true}},
		{name: "'not installed' lines on stderr are accepted too", stdout: "git\n", stderr: "package flashrom is not installed\npackage golang is not installed\n", code: 2,
			want: map[string]bool{"git": true}},
		{name: "rpmdb error is an error, not 'install everything'",
			stdout:  "package git is not installed\npackage flashrom is not installed\npackage golang is not installed\n",
			stderr:  "error: rpmdb: BDB0113 Thread/process 4242/140 failed: BDB1507 Thread died in Berkeley DB library\nerror: cannot open Packages database in /var/lib/rpm\n",
			code:    3,
			wantErr: "rpm -q: exit status 3: error: rpmdb: BDB0113 Thread/process 4242/140 failed: BDB1507 Thread died in Berkeley DB library\nerror: cannot open Packages database in /var/lib/rpm"},
		{name: "non-zero exit without any 'not installed' line is an error", code: 1,
			wantErr: "rpm -q: exit status 1"},
		{name: "a warning on stderr is ignored",
			stdout: "git\npackage flashrom is not installed\ngolang\n",
			stderr: "warning: Found bdb Packages database while attempting sqlite backend: using bdb backend.\n", code: 1,
			want: map[string]bool{"git": true, "golang": true}},
		{name: "warning prefix is case-insensitive and may be indented", stdout: "git\nflashrom\ngolang\n",
			stderr: "  Warning: something benign\n", code: 0,
			want: map[string]bool{"git": true, "flashrom": true, "golang": true}},
		{name: "a warning next to an error is still an error", stdout: "git\nflashrom\ngolang\n",
			stderr: "warning: Found bdb Packages database\nerror: cannot open Packages database in /var/lib/rpm\n", code: 0,
			wantErr: "rpm -q: exit status 0: warning: Found bdb Packages database\nerror: cannot open Packages database in /var/lib/rpm"},
	})
}

func TestParseDpkg(t *testing.T) {
	names := []string{"git", "golang-go", "flashrom"}
	runParseCases(t, parseDpkg, names, []parseCase{
		// db:Status-Status prints "installed" for held packages too ("hold ok installed").
		{name: "all installed", stdout: "git\tinstalled\ngolang-go\tinstalled\nflashrom\tinstalled\n", code: 0,
			want: map[string]bool{"git": true, "golang-go": true, "flashrom": true}},
		{name: "only exactly 'installed' counts", stdout: "git\tinstalled\ngolang-go\thalf-installed\nflashrom\tunpacked\n", code: 0,
			want: map[string]bool{"git": true}},
		{name: "unknown names on stderr, exit 1; known but removed is not installed",
			stdout: "git\tinstalled\nflashrom\tconfig-files\n",
			stderr: "dpkg-query: no packages found matching golang-go\n", code: 1,
			want: map[string]bool{"git": true}},
		{name: "a real failure is an error", stderr: "dpkg-query: error: parsing file '/var/lib/dpkg/status' near line 4:\n duplicate value for 'Package' field\n", code: 2,
			wantErr: "dpkg-query: exit status 2: dpkg-query: error: parsing file '/var/lib/dpkg/status' near line 4:\n duplicate value for 'Package' field"},
		{name: "unexpected stderr with exit 1 is an error", stderr: "dpkg-query: error: cannot access archive\n", code: 1,
			wantErr: "dpkg-query: exit status 1: dpkg-query: error: cannot access archive"},
		{name: "a warning on stderr is ignored", stdout: "git\tinstalled\nflashrom\tinstalled\n",
			stderr: "warning: parsing file '/var/lib/dpkg/status' near line 42 package 'foo': missing 'Maintainer' field\ndpkg-query: no packages found matching golang-go\n", code: 1,
			want: map[string]bool{"git": true, "flashrom": true}},
		{name: "warning prefix is case-insensitive and may be indented", stdout: "git\tinstalled\ngolang-go\tinstalled\nflashrom\tinstalled\n",
			stderr: "  WARNING: something benign\n", code: 0,
			want: map[string]bool{"git": true, "golang-go": true, "flashrom": true}},
		{name: "dpkg's real two-line warning is ignored", stdout: "git\tinstalled\nflashrom\tinstalled\n",
			stderr: "dpkg-query: warning: parsing file '/var/lib/dpkg/status' near line 5 package 'foo':\n missing 'Maintainer' field\ndpkg-query: no packages found matching golang-go\n", code: 1,
			want: map[string]bool{"git": true, "flashrom": true}},
		{name: "a dpkg: warning prefix is ignored too", stdout: "git\tinstalled\ngolang-go\tinstalled\nflashrom\tinstalled\n",
			stderr: "dpkg: warning: something benign\n", code: 0,
			want: map[string]bool{"git": true, "golang-go": true, "flashrom": true}},
		{name: "a warning followed by a real error is an error",
			stderr: "dpkg-query: warning: parsing file '/var/lib/dpkg/status' near line 5 package 'foo':\n missing 'Maintainer' field\ndpkg-query: error: cannot access archive\n", code: 1,
			wantErr: "dpkg-query: exit status 1: dpkg-query: warning: parsing file '/var/lib/dpkg/status' near line 5 package 'foo':\n missing 'Maintainer' field\ndpkg-query: error: cannot access archive"},
		{name: "an indented line after an error is an error",
			stderr: "dpkg-query: error: parsing file '/var/lib/dpkg/status' near line 4:\n duplicate value for 'Package' field\n", code: 1,
			wantErr: "dpkg-query: exit status 1: dpkg-query: error: parsing file '/var/lib/dpkg/status' near line 4:\n duplicate value for 'Package' field"},
	})
}
