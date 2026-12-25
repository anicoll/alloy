package editors

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"strings"
	"testing"
)

func TestVSIX(t *testing.T) {
	data, err := VSIX(`C:\bin\alloyc.exe`)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name], err = io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"[Content_Types].xml", "extension.vsixmanifest"} {
		var x struct{ XMLName xml.Name }
		if err := xml.Unmarshal(files[name], &x); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	var server string
	if err := json.Unmarshal(files["extension/server.json"], &server); err != nil || server != `C:\bin\alloyc.exe` {
		t.Errorf("server.json: %q %v", server, err)
	}
	// Every file package.json names is there.
	var p any
	if err := json.Unmarshal(files["extension/package.json"], &p); err != nil {
		t.Fatal(err)
	}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			if name, ok := strings.CutPrefix(v, "./"); ok && files["extension/"+name] == nil {
				t.Errorf("package.json names %s, which isn't packed", name)
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		case map[string]any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(p)

	// The package carries the licence, the same text as the copies above it.
	for _, name := range []string{"../LICENSE", "../../LICENSE"} {
		want, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(files["extension/LICENSE.txt"], want) {
			t.Errorf("vscode/LICENSE.txt differs from %s", name)
		}
	}
}
