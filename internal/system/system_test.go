package system_test

import (
	"testing"

	"github.com/Codenburg/cdots/internal/system"
)

func TestParseOSRelease(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
		wantErr string
	}{
		{name: "cachyos unquoted", content: "NAME=\"CachyOS Linux\"\nID=cachyos\nID_LIKE=arch\n", want: "cachyos"},
		{name: "fedora double quoted", content: "ID=\"fedora\"\nVERSION_ID=40\n", want: "fedora"},
		{name: "linuxmint single quoted maps to mint", content: "# comment\nID='linuxmint'\nID_LIKE=\"ubuntu debian\"\n", want: "mint"},
		{name: "ID_LIKE is not ID", content: "ID_LIKE=arch\nID=cachyos\n", want: "cachyos"},
		{name: "surrounding whitespace", content: "  ID=fedora  \n", want: "fedora"},
		{name: "unsupported ID", content: "ID=ubuntu\nID_LIKE=debian\n", wantErr: `unsupported distro "ubuntu" (supported: cachyos, fedora, mint)`},
		{name: "mint ID is not linuxmint", content: "ID=mint\n", wantErr: `unsupported distro "mint" (supported: cachyos, fedora, mint)`},
		{name: "missing ID", content: "NAME=Something\nID_LIKE=arch\n", wantErr: "os-release has no ID field"},
		{name: "empty content", content: "", wantErr: "os-release has no ID field"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := system.ParseOSRelease(tt.content)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("ParseOSRelease() error = %v, want %q", err, tt.wantErr)
				}
				if got != "" {
					t.Fatalf("ParseOSRelease() = %q on error, want empty", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseOSRelease() unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("ParseOSRelease() = %q, want %q", got, tt.want)
			}
		})
	}
}
