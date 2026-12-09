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
		{tool: "dpkg-query", want: []string{"dpkg-query", "-W", "--showformat=${Package}\t${Status}\n", "git", "flashrom"}},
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
	})
}

func TestParseDpkg(t *testing.T) {
	names := []string{"git", "golang-go", "flashrom"}
	runParseCases(t, parseDpkg, names, []parseCase{
		{name: "all installed", stdout: "git\tinstall ok installed\ngolang-go\tinstall ok installed\nflashrom\tinstall ok installed\n", code: 0,
			want: map[string]bool{"git": true, "golang-go": true, "flashrom": true}},
		{name: "unknown names on stderr, exit 1; known but removed is not installed",
			stdout: "git\tinstall ok installed\nflashrom\tdeinstall ok config-files\n",
			stderr: "dpkg-query: no packages found matching golang-go\n", code: 1,
			want: map[string]bool{"git": true}},
		{name: "a real failure is an error", stderr: "dpkg-query: error: parsing file '/var/lib/dpkg/status' near line 4:\n duplicate value for 'Package' field\n", code: 2,
			wantErr: "dpkg-query: exit status 2: dpkg-query: error: parsing file '/var/lib/dpkg/status' near line 4:\n duplicate value for 'Package' field"},
		{name: "unexpected stderr with exit 1 is an error", stderr: "dpkg-query: error: cannot access archive\n", code: 1,
			wantErr: "dpkg-query: exit status 1: dpkg-query: error: cannot access archive"},
	})
}
