package apply_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Codenburg/cdots/internal/apply"
	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/plan"
)

func item(kind, name string, install bool) plan.Item {
	status := plan.StatusOK
	if install {
		status = plan.StatusInstall
	}
	return plan.Item{Kind: kind, Name: name, Status: status}
}

var scripts = []config.Script{
	{Name: "fnm", Path: "/repo/scripts/fnm.sh"},
	{Name: "node", Path: "/repo/scripts/node.sh"},
	{Name: "brave", Path: "/repo/scripts/brave.fedora.sh"},
}

var dots = apply.Dotfiles{
	Links: []dotfiles.Link{
		{Rel: ".config/alacritty/alacritty.toml", Source: "/repo/home/.config/alacritty/alacritty.toml"},
		{Rel: ".config/fish/conf.d/fnm.fish", Source: "/repo/home/.config/fish/conf.d/fnm.fish"},
		{Rel: ".config/fish/config.fish", Source: "/repo/home/.config/fish/config.fish"},
	},
	Home:   "/home/u",
	Backup: "/home/u/.local/state/cdots/backup/20261209-150405",
}

func scriptStep(name, path string) apply.Step {
	return apply.Step{
		Name:     "script " + name,
		Commands: [][]string{{"bash", "-euo", "pipefail", "-c", `source "$0"; install`, path}},
		Check:    []string{"bash", "-euo", "pipefail", "-c", `source "$0"; installed`, path},
	}
}

func TestSteps(t *testing.T) {
	tests := []struct {
		name  string
		items []plan.Item
		want  []apply.Step
	}{
		{
			name: "cachyos: one pacman command for all missing names, paru without sudo, remote, flatpaks, scripts in order",
			items: []plan.Item{
				item("pacman", "git", false),
				item("pacman", "flashrom", true),
				item("pacman", "flatpak", true),
				item("aur", "balena-etcher", true),
				item("remote", "flathub", true),
				item("flatpak", "org.telegram.desktop", true),
				item("flatpak", "com.github.tchx84.Flatseal", false),
				item("flatpak", "com.rtosta.zapzap", true),
				item("script", "fnm", true),
				item("script", "node", true),
			},
			want: []apply.Step{
				{Name: "pacman flashrom flatpak", Commands: [][]string{{"sudo", "pacman", "-Syu", "--needed", "--noconfirm", "flashrom", "flatpak"}}, Retry: []apply.Step{
					{Name: "pacman flashrom", Commands: [][]string{{"sudo", "pacman", "-Su", "--needed", "--noconfirm", "flashrom"}}},
					{Name: "pacman flatpak", Commands: [][]string{{"sudo", "pacman", "-Su", "--needed", "--noconfirm", "flatpak"}}},
				}},
				{Name: "aur balena-etcher", Commands: [][]string{{"paru", "-S", "--needed", "--noconfirm", "balena-etcher"}}},
				{Name: "remote flathub", Commands: [][]string{{"flatpak", "remote-add", "--user", "--if-not-exists", "flathub", "https://dl.flathub.org/repo/flathub.flatpakrepo"}}},
				{Name: "flatpak org.telegram.desktop com.rtosta.zapzap", Commands: [][]string{{"flatpak", "install", "--user", "-y", "--noninteractive", "flathub", "org.telegram.desktop", "com.rtosta.zapzap"}}, Retry: []apply.Step{
					{Name: "flatpak org.telegram.desktop", Commands: [][]string{{"flatpak", "install", "--user", "-y", "--noninteractive", "flathub", "org.telegram.desktop"}}},
					{Name: "flatpak com.rtosta.zapzap", Commands: [][]string{{"flatpak", "install", "--user", "-y", "--noninteractive", "flathub", "com.rtosta.zapzap"}}},
				}},
				scriptStep("fnm", "/repo/scripts/fnm.sh"),
				scriptStep("node", "/repo/scripts/node.sh"),
			},
		},
		{
			name:  "fedora refreshes metadata in the batch install; retries do not refresh again",
			items: []plan.Item{item("dnf", "gh", true), item("dnf", "golang", true)},
			want: []apply.Step{
				{Name: "dnf gh golang", Commands: [][]string{{"sudo", "dnf", "install", "-y", "--refresh", "gh", "golang"}}, Retry: []apply.Step{
					{Name: "dnf gh", Commands: [][]string{{"sudo", "dnf", "install", "-y", "gh"}}},
					{Name: "dnf golang", Commands: [][]string{{"sudo", "dnf", "install", "-y", "golang"}}},
				}},
			},
		},
		{
			name:  "mint runs apt-get update, then a noninteractive install",
			items: []plan.Item{item("apt", "git", false), item("apt", "golang-go", true)},
			want: []apply.Step{
				{Name: "apt golang-go", Commands: [][]string{
					{"sudo", "apt-get", "update"},
					{"sudo", "env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "install", "-y", "golang-go"},
				}},
			},
		},
		{
			name:  "mint retries a failed batch name by name without a second apt-get update",
			items: []plan.Item{item("apt", "gh", true), item("apt", "golang-go", true)},
			want: []apply.Step{
				{Name: "apt gh golang-go", Commands: [][]string{
					{"sudo", "apt-get", "update"},
					{"sudo", "env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "install", "-y", "gh", "golang-go"},
				}, Retry: []apply.Step{
					{Name: "apt gh", Commands: [][]string{{"sudo", "env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "install", "-y", "gh"}}},
					{Name: "apt golang-go", Commands: [][]string{{"sudo", "env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "install", "-y", "golang-go"}}},
				}},
			},
		},
		{
			name:  "aur only: a plain pacman -Syu first, then paru as the user, retried without sudo",
			items: []plan.Item{item("pacman", "git", false), item("aur", "balena-etcher", true), item("aur", "herdr-bin", true)},
			want: []apply.Step{
				{Name: "pacman -Syu", Commands: [][]string{{"sudo", "pacman", "-Syu", "--needed", "--noconfirm"}}},
				{Name: "aur balena-etcher herdr-bin", Commands: [][]string{{"paru", "-S", "--needed", "--noconfirm", "balena-etcher", "herdr-bin"}}, Retry: []apply.Step{
					{Name: "aur balena-etcher", Commands: [][]string{{"paru", "-S", "--needed", "--noconfirm", "balena-etcher"}}},
					{Name: "aur herdr-bin", Commands: [][]string{{"paru", "-S", "--needed", "--noconfirm", "herdr-bin"}}},
				}},
			},
		},
		{
			name:  "aur only, no native packages listed: the -Syu still runs before paru",
			items: []plan.Item{item("aur", "balena-etcher", true)},
			want: []apply.Step{
				{Name: "pacman -Syu", Commands: [][]string{{"sudo", "pacman", "-Syu", "--needed", "--noconfirm"}}},
				{Name: "aur balena-etcher", Commands: [][]string{{"paru", "-S", "--needed", "--noconfirm", "balena-etcher"}}},
			},
		},
		{
			name:  "aur item before native ones: the pacman step takes the aur position and the later native names, ahead of paru",
			items: []plan.Item{item("aur", "balena-etcher", true), item("pacman", "flashrom", true), item("pacman", "flatpak", true)},
			want: []apply.Step{
				{Name: "pacman flashrom flatpak", Commands: [][]string{{"sudo", "pacman", "-Syu", "--needed", "--noconfirm", "flashrom", "flatpak"}}, Retry: []apply.Step{
					{Name: "pacman flashrom", Commands: [][]string{{"sudo", "pacman", "-Su", "--needed", "--noconfirm", "flashrom"}}},
					{Name: "pacman flatpak", Commands: [][]string{{"sudo", "pacman", "-Su", "--needed", "--noconfirm", "flatpak"}}},
				}},
				{Name: "aur balena-etcher", Commands: [][]string{{"paru", "-S", "--needed", "--noconfirm", "balena-etcher"}}},
			},
		},
		{
			name:  "one native package: -Syu with it, no retry",
			items: []plan.Item{item("pacman", "flashrom", true), item("aur", "balena-etcher", false)},
			want: []apply.Step{
				{Name: "pacman flashrom", Commands: [][]string{{"sudo", "pacman", "-Syu", "--needed", "--noconfirm", "flashrom"}}},
			},
		},
		{
			name: "flathub remote already present: only the apps are installed",
			items: []plan.Item{
				item("remote", "flathub", false),
				item("flatpak", "org.telegram.desktop", true),
			},
			want: []apply.Step{
				{Name: "flatpak org.telegram.desktop", Commands: [][]string{{"flatpak", "install", "--user", "-y", "--noninteractive", "flathub", "org.telegram.desktop"}}},
			},
		},
		{
			name:  "one script step per missing script, in plan order, using the resolved path",
			items: []plan.Item{item("script", "brave", true), item("script", "fnm", false), item("script", "node", true)},
			want: []apply.Step{
				scriptStep("brave", "/repo/scripts/brave.fedora.sh"),
				scriptStep("node", "/repo/scripts/node.sh"),
			},
		},
		{
			name: "everything ok: nothing to do",
			items: []plan.Item{
				item("pacman", "git", false),
				item("aur", "balena-etcher", false),
				item("remote", "flathub", false),
				item("flatpak", "org.telegram.desktop", false),
				item("script", "fnm", false),
			},
			want: nil,
		},
		{
			name:  "empty plan: nothing to do",
			items: nil,
			want:  nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := apply.Steps(plan.Plan{Items: tt.items}, scripts, dots)
			if err != nil {
				t.Fatalf("Steps() unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Steps() =\n%#v\nwant\n%#v", got, tt.want)
			}
		})
	}
}

func TestSteps_Links(t *testing.T) {
	items := []plan.Item{
		{Kind: "script", Name: "fnm", Status: plan.StatusInstall},
		{Kind: "link", Name: "~/.config/alacritty/alacritty.toml", Status: plan.StatusLink},
		{Kind: "link", Name: "~/.config/fish/conf.d/fnm.fish", Status: plan.StatusOK},
		{Kind: "link", Name: "~/.config/fish/config.fish", Status: plan.StatusReplace},
	}
	got, err := apply.Steps(plan.Plan{Items: items}, scripts, dots)
	if err != nil {
		t.Fatalf("Steps() unexpected error: %v", err)
	}
	want := []apply.Step{
		scriptStep("fnm", "/repo/scripts/fnm.sh"),
		{Name: "link ~/.config/alacritty/alacritty.toml", Link: &dotfiles.Op{
			Home: "/home/u", Rel: ".config/alacritty/alacritty.toml", Source: "/repo/home/.config/alacritty/alacritty.toml",
		}},
		{Name: "replace ~/.config/fish/config.fish", Link: &dotfiles.Op{
			Home: "/home/u", Rel: ".config/fish/config.fish", Source: "/repo/home/.config/fish/config.fish",
			Backup: "/home/u/.local/state/cdots/backup/20261209-150405",
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Steps() =\n%#v\nwant\n%#v", got, want)
	}
}

func TestSteps_Unlink(t *testing.T) {
	items := []plan.Item{{Kind: "link", Name: "~/.config/old/gone.conf", Status: plan.StatusUnlink}}
	d := dots
	d.RepoHome = "/repo/home"
	got, err := apply.Steps(plan.Plan{Items: items}, scripts, d)
	if err != nil {
		t.Fatalf("Steps() unexpected error: %v", err)
	}
	want := []apply.Step{{Name: "unlink ~/.config/old/gone.conf", Link: &dotfiles.Op{
		Home: "/home/u", Rel: ".config/old/gone.conf", Source: "/repo/home", Unlink: true,
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Steps() =\n%#v\nwant\n%#v", got, want)
	}
}

func TestSteps_LinkInspectError(t *testing.T) {
	inspectErr := errors.New("lstat /home/u/.config/fish/config.fish: not a directory")
	d := dots
	d.States = map[string]dotfiles.State{".config/fish/config.fish": {Err: inspectErr}}
	items := []plan.Item{
		{Kind: "link", Name: "~/.config/alacritty/alacritty.toml", Status: plan.StatusLink},
		{Kind: "link", Name: "~/.config/fish/config.fish", Status: plan.StatusReplace},
	}
	got, err := apply.Steps(plan.Plan{Items: items}, scripts, d)
	if err != nil {
		t.Fatalf("Steps() unexpected error: %v", err)
	}
	want := []apply.Step{
		{Name: "link ~/.config/alacritty/alacritty.toml", Link: &dotfiles.Op{
			Home: "/home/u", Rel: ".config/alacritty/alacritty.toml", Source: "/repo/home/.config/alacritty/alacritty.toml",
		}},
		{Name: "replace ~/.config/fish/config.fish", Link: &dotfiles.Op{
			Home: "/home/u", Rel: ".config/fish/config.fish", Source: "/repo/home/.config/fish/config.fish",
			Backup: "/home/u/.local/state/cdots/backup/20261209-150405", Err: inspectErr,
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Steps() =\n%#v\nwant\n%#v", got, want)
	}
}

func TestSteps_Errors(t *testing.T) {
	tests := []struct {
		name string
		item plan.Item
		want string
	}{
		{name: "script without a resolved path", item: item("script", "zed", true), want: `script "zed": no resolved path`},
		{name: "unknown item kind", item: item("snap", "x", true), want: `unknown item kind "snap" for "x"`},
		{name: "link without a repo file", item: plan.Item{Kind: "link", Name: "~/.zshrc", Status: plan.StatusLink}, want: `link "~/.zshrc": no file under home/`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := apply.Steps(plan.Plan{Items: []plan.Item{tt.item}}, scripts, dots)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("Steps() error = %v, want %q", err, tt.want)
			}
		})
	}
}
