package main

import (
	"os"
	"strings"
	"testing"
)

func TestSourceBuildInstructions(t *testing.T) {
	for _, path := range []string{"README.md", "website/layouts/home.html"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		for _, snippet := range []string{"cd tssh\npython3 scripts/build.py tssh", "dist/bin/tssh.exe"} {
			if !strings.Contains(text, snippet) {
				t.Errorf("%s missing %q", path, snippet)
			}
		}
		if !strings.Contains(strings.ReplaceAll(text, "dist/bin/tssh.exe", ""), "dist/bin/tssh") {
			t.Errorf("%s missing the Unix output path", path)
		}
		if strings.Contains(text, "go build -o tssh .") {
			t.Errorf("%s directs go build into the tssh package directory", path)
		}
	}
}
