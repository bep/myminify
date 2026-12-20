package myminify_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bep/myminify"
)

// To update the golden files, run `go test -update`.
var update = flag.Bool("update", false, "update the golden files")

func TestGolden(t *testing.T) {
	if *update {
		t.Log("Updating golden files...")
	}

	goldenDir := "golden"
	goldenDirIn := filepath.Join(goldenDir, "in")
	goldenDirOut := filepath.Join(goldenDir, "out")

	if *update {
		if err := os.RemoveAll(goldenDirOut); err != nil {
			t.Fatalf("failed to remove existing golden output directory: %v", err)
		}
		if err := os.MkdirAll(goldenDirOut, 0o755); err != nil {
			t.Fatalf("failed to create golden output directory: %v", err)
		}
	}

	m, err := myminify.New(myminify.Options{})
	if err != nil {
		t.Fatalf("failed to create minifier: %v", err)
	}

	err = filepath.WalkDir(goldenDirIn, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}

		relPath, err := filepath.Rel(goldenDirIn, path)
		if err != nil {
			return err
		}
		mediaType, ok := mediaTypeFromExt(filepath.Ext(path))
		if !ok {
			t.Fatalf("unsupported golden file extension for %s", path)
		}

		t.Run(filepath.ToSlash(relPath), func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("failed to read input file: %v", err)
			}
			inLF := toUnixLineEndings(string(raw))
			goldenPath := filepath.Join(goldenDirOut, relPath)

			check := func(input string, writeGolden bool) {
				t.Helper()
				output, err := m.String(mediaType, input)
				if err != nil {
					t.Fatalf("failed to minify %s: %v", mediaType, err)
				}

				if writeGolden {
					if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
						t.Fatalf("failed to create golden subdir: %v", err)
					}
					if err := os.WriteFile(goldenPath, []byte(output), 0o644); err != nil {
						t.Fatalf("failed to write golden file: %v", err)
					}
					return
				}

				expectedBytes, err := os.ReadFile(goldenPath)
				if err != nil {
					t.Fatalf("failed to read golden file %s: %v", goldenPath, err)
				}
				expected := toUnixLineEndings(string(expectedBytes))
				gotNorm := toUnixLineEndings(output)
				if gotNorm != expected {
					t.Errorf("output does not match golden file.\nGot:\n%s\nExpected:\n%s", gotNorm, expected)
				}

				// Verify idempotency.
				output2, err := m.String(mediaType, output)
				if err != nil {
					t.Fatalf("failed to minify output second time: %v", err)
				}
				if output != output2 {
					t.Errorf("output is not idempotent.\nFirst:\n%s\nSecond:\n%s", output, output2)
				}

				// Format-specific structural validation.
				switch mediaType {
				case "text/html":
					if msg := diffHTMLDOM([]byte(input), []byte(output)); msg != "" {
						t.Errorf("HTML5 DOM mismatch vs input: %s", msg)
					}
				case "application/json":
					if json.Valid([]byte(input)) {
						var std bytes.Buffer
						if err := json.Compact(&std, []byte(input)); err != nil {
							t.Fatalf("json.Compact failed: %v", err)
						}
						if output != std.String() {
							t.Errorf("JSON output differs from json.Compact.\nGot:\n%s\nWant:\n%s", output, std.String())
						}
					}
				case "text/xml", "image/svg+xml":
					if isValidXML([]byte(input)) && !isValidXML([]byte(output)) {
						t.Errorf("minified %s is not well-formed XML:\n%s", mediaType, output)
					}
				}
			}

			check(inLF, *update)
			if !*update {
				check(toWindowsLineEndings(inLF), false)
			}
		})
		return nil
	})
	if err != nil {
		t.Fatalf("failed to walk %s: %v", goldenDirIn, err)
	}
}

func mediaTypeFromExt(ext string) (string, bool) {
	switch strings.ToLower(ext) {
	case ".html", ".htm":
		return "text/html", true
	case ".xml":
		return "text/xml", true
	case ".svg":
		return "image/svg+xml", true
	case ".json":
		return "application/json", true
	default:
		return "", false
	}
}

func toUnixLineEndings(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

func toWindowsLineEndings(s string) string {
	return strings.ReplaceAll(s, "\n", "\r\n")
}
