// Package editors holds the editor support that alloyc can install.
package editors

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed vscode
var vscode embed.FS

const contentTypes = `<?xml version="1.0" encoding="utf-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="json" ContentType="application/json"/><Default Extension="js" ContentType="application/javascript"/><Default Extension="svg" ContentType="image/svg+xml"/><Default Extension="md" ContentType="text/markdown"/><Default Extension="txt" ContentType="text/plain"/><Default Extension="vsixmanifest" ContentType="text/xml"/></Types>
`

const manifest = `<?xml version="1.0" encoding="utf-8"?>
<PackageManifest Version="2.0.0" xmlns="http://schemas.microsoft.com/developer/vsx-schema/2011">
<Metadata><Identity Language="en-US" Id="%s" Version="%s" Publisher="%s"/><DisplayName>%s</DisplayName><Description xml:space="preserve">%s</Description><Categories>Programming Languages</Categories><License>extension/LICENSE.txt</License><Properties><Property Id="Microsoft.VisualStudio.Code.Engine" Value="%s"/></Properties></Metadata>
<Installation><InstallationTarget Id="Microsoft.VisualStudio.Code"/></Installation>
<Dependencies/>
<Assets><Asset Type="Microsoft.VisualStudio.Code.Manifest" Path="extension/package.json" Addressable="true"/><Asset Type="Microsoft.VisualStudio.Services.Content.Details" Path="extension/README.md" Addressable="true"/><Asset Type="Microsoft.VisualStudio.Services.Content.License" Path="extension/LICENSE.txt" Addressable="true"/></Assets>
</PackageManifest>
`

// VSIX is the VS Code extension as a package that VS Code installs. server is
// the alloyc it runs unless a setting says otherwise; "" is the one on the path.
func VSIX(server string) ([]byte, error) {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	add := func(name string, data []byte) error {
		w, err := z.Create(name)
		if err == nil {
			_, err = w.Write(data)
		}
		return err
	}
	data, err := vscode.ReadFile("vscode/package.json")
	if err != nil {
		return nil, err
	}
	var p struct {
		Name, DisplayName, Description, Version, Publisher string
		Engines                                            struct{ VSCode string }
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, err
	}
	if err := add("[Content_Types].xml", []byte(contentTypes)); err != nil {
		return nil, err
	}
	m := fmt.Sprintf(manifest, p.Name, p.Version, p.Publisher, p.DisplayName, p.Description, p.Engines.VSCode)
	if err := add("extension.vsixmanifest", []byte(m)); err != nil {
		return nil, err
	}
	err = fs.WalkDir(vscode, "vscode", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := vscode.ReadFile(path)
		if err != nil {
			return err
		}
		return add("extension"+strings.TrimPrefix(path, "vscode"), data)
	})
	if err != nil {
		return nil, err
	}
	if server != "" {
		data, err := json.Marshal(server)
		if err != nil {
			return nil, err
		}
		if err := add("extension/server.json", data); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
