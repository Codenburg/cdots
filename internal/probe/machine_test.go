package probe

import (
	"reflect"
	"testing"
)

// Real output of each query.
func TestMachineParsers(t *testing.T) {
	for _, tt := range []struct {
		name      string
		got, want any
	}{
		{"pacman -Qq", parseNames("ada\nzed\n"), []string{"ada", "zed"}},
		{"rpm -qa: a name with several versions is one", parseNames("gpg-pubkey\ngpg-pubkey\nkernel-core\n"), []string{"gpg-pubkey", "kernel-core"}},
		{"no names", parseNames(""), []string(nil)},
		{"dpkg-query: only installed", parseStatus("git\tinstalled\nold\tconfig-files\nlibc6\tinstalled\nlibc6\tinstalled\n"), []string{"git", "libc6"}},
		{
			"apt-get -s -qq remove: Remv lines, not the NOTE",
			parseRemv("NOTE: This is only a simulation!\n      apt-get needs root privileges for real execution.\n" +
				"      Keep also in mind that locking is deactivated,\n      so don't depend on the relevance to the real current situation!\n" +
				"Remv ubuntu-standard [1.539.2]\nRemv nano [7.2-2ubuntu0.2]\nRemv libfoo:i386 [1.0]\n"),
			[]string{"ubuntu-standard", "nano", "libfoo"},
		},
		{
			"flatpak list --app",
			parseApps("com.github.tchx84.Flatseal\tuser\norg.telegram.desktop\tsystem\n"),
			[]App{{ID: "com.github.tchx84.Flatseal", User: true}, {ID: "org.telegram.desktop"}},
		},
		{"getent passwd", parseShell("ace:x:1000:1000:Ace:/home/ace:/bin/fish\n"), "/bin/fish"},
		{"getent passwd without a shell field", parseShell("ace\n"), ""},
		{"pacman and apt list the package itself", others([]string{"zed", "npm", "ada"}, "ada"), []string{"zed", "npm"}},
		{"dnf does not", others([]string{"zed", "npm"}, "ada"), []string{"zed", "npm"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if !reflect.DeepEqual(tt.got, tt.want) {
				t.Errorf("got %q, want %q", tt.got, tt.want)
			}
		})
	}
}

func TestDependentsArgv(t *testing.T) {
	for distro, want := range map[string][]string{
		"cachyos": {"pacman", "--config", "/dev/null", "-Rc", "--print", "--print-format", "%n", "ada"},
		"fedora":  {"dnf", "-q", "repoquery", "--installed", "--whatrequires", "ada", "--recursive", "--qf", `%{name}\n`},
		"mint":    {"apt-get", "-s", "-qq", "remove", "ada"},
	} {
		if got := dependentsArgv(distro, "ada"); !reflect.DeepEqual(got, want) {
			t.Errorf("dependentsArgv(%s) = %q, want %q", distro, got, want)
		}
	}
}
