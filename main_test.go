package main

import (
	"flag"
	"io"
	"reflect"
	"testing"
)

// S1: --skip takes a comma list, and repeating it adds to the list: no
// skipped name is ever lost.
func TestListFlag(t *testing.T) {
	var skip listFlag
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Var(&skip, "skip", "")
	if err := fs.Parse([]string{"--skip", "git", "--skip", " vim, ,~/.bashrc", "--skip="}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"git", "vim", "~/.bashrc"}; !reflect.DeepEqual([]string(skip), want) {
		t.Errorf("skip = %q, want %q", skip, want)
	}
}
