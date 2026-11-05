package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSyncConfigVersion(t *testing.T) {
	for _, tc := range []struct {
		name string
		eol  string
	}{
		{name: "lf", eol: "\n"},
		{name: "crlf", eol: "\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "build"), 0o755); err != nil {
				t.Fatal(err)
			}

			target := targetsFor("0.0.3")[0]
			path := filepath.Join(root, target.path)
			content := "version: '3'" + tc.eol + "info:" + tc.eol + "  version: \"0.0.1\"" + tc.eol
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}

			if err := sync(root, target); err != nil {
				t.Fatalf("sync: %v", err)
			}

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want := "version: '3'" + tc.eol + "info:" + tc.eol + "  version: \"0.0.3\"" + tc.eol
			if string(got) != want {
				t.Fatalf("got %q, want %q", got, want)
			}

			if err := sync(root, target); err != nil {
				t.Fatalf("second sync: %v", err)
			}
		})
	}
}

func TestSyncWindowsInfoVersion(t *testing.T) {
	root := t.TempDir()
	target := targetForPath(t, "build", "windows", "info.json")
	path := filepath.Join(root, target.path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	content := `{"fixed":{"file_version":"0.0.1","product_version":"0.0.1"},` +
		`"info":{"0409":{"FileVersion":"0.0.1","ProductVersion":"0.0.1"}}}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := sync(root, target); err != nil {
		t.Fatalf("sync: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"fixed":{"file_version":"0.0.3","product_version":"0.0.3"},` +
		`"info":{"0409":{"FileVersion":"0.0.3","ProductVersion":"0.0.3"}}}`
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSyncManifestVersion(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, filepath.Join("build", "config.yml"),
		"info:\n  productIdentifier: \"com.litai686.trojan-go-desktop\"\n")

	manifestPath := filepath.Join("build", "windows", "wails.exe.manifest")
	dependency := `            <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>`
	content := `    <assemblyIdentity type="win32" name="com.litai686.trojan-go-desktop" version="0.0.1" processorArchitecture="*"/>` + "\n" + dependency + "\n"
	writeFile(t, root, manifestPath, content)

	if err := syncManifest(root, "0.0.3"); err != nil {
		t.Fatalf("syncManifest: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(root, manifestPath))
	if err != nil {
		t.Fatal(err)
	}
	want := `    <assemblyIdentity type="win32" name="com.litai686.trojan-go-desktop" version="0.0.3" processorArchitecture="*"/>` + "\n" + dependency + "\n"
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func writeFile(t *testing.T, root, path, content string) {
	t.Helper()
	full := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func targetForPath(t *testing.T, path ...string) target {
	t.Helper()
	want := filepath.Join(path...)
	for _, target := range targetsFor("0.0.3") {
		if target.path == want {
			return target
		}
	}
	t.Fatalf("no sync target for %s", want)
	return target{}
}
