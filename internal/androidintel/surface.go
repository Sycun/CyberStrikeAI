// Package androidintel provides pure-Go offline static surface extraction for
// Android APK / AAB archives and embedded DEX / binary AndroidManifest.xml files.
package androidintel

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"

	"cyberstrike-ai/internal/codegraph"
	"cyberstrike-ai/internal/mcp"
	"cyberstrike-ai/internal/mcp/builtin"
)

var (
	apkPermRe   = regexp.MustCompile(`android\.permission\.[A-Z0-9_]+`)
	apkURLRe    = regexp.MustCompile(`https?://[A-Za-z0-9._~:/?#\[\]@!$&'()*+,;=%\-]{4,160}`)
	apkSchemeRe = regexp.MustCompile(`\b[a-z][a-z0-9+\-.]{2,20}://[A-Za-z0-9._/\-]{2,80}`)
)

type AndroidSurfaceReport struct {
	EntryCount       int      `json:"entry_count"`
	DEXFiles         []string `json:"dex_files"`
	NativeLibraries  []string `json:"native_libraries"`
	Permissions      []string `json:"permissions"`
	NetworkConfigXML bool     `json:"has_network_security_config"`
	SigningEntries   []string `json:"signing_entries"`
	Endpoints        []string `json:"discovered_endpoints"`
	CustomSchemes    []string `json:"custom_uri_schemes"`
}

type Service struct {
	confiner *codegraph.Service
}

func NewService(allowedRootsFn func() []string) *Service {
	return &Service{confiner: codegraph.NewService(allowedRootsFn)}
}

func (s *Service) AnalyzeAPK(requestedPath string) (*AndroidSurfaceReport, error) {
	safePath, err := s.confiner.ConfinePath(requestedPath)
	if err != nil {
		return nil, err
	}
	zr, err := zip.OpenReader(safePath)
	if err != nil {
		return nil, fmt.Errorf("无法作为 APK/ZIP 归档打开: %w", err)
	}
	defer zr.Close()

	rep := &AndroidSurfaceReport{
		EntryCount: len(zr.File),
	}
	perms := map[string]bool{}
	urls := map[string]bool{}
	schemes := map[string]bool{}

	for _, f := range zr.File {
		name := f.Name
		lower := strings.ToLower(name)
		switch {
		case strings.HasSuffix(lower, ".dex"):
			rep.DEXFiles = append(rep.DEXFiles, name)
			if f.UncompressedSize64 <= 24<<20 {
				if raw, err := readZipEntry(f, 24<<20); err == nil {
					collectStringsFromBytes(raw, perms, urls, schemes)
				}
			}
		case strings.HasPrefix(lower, "lib/") && strings.HasSuffix(lower, ".so"):
			rep.NativeLibraries = append(rep.NativeLibraries, name)
		case strings.HasPrefix(lower, "meta-inf/") && (strings.HasSuffix(lower, ".rsa") || strings.HasSuffix(lower, ".dsa") || strings.HasSuffix(lower, ".ec") || strings.HasSuffix(lower, ".sf")):
			rep.SigningEntries = append(rep.SigningEntries, name)
		case strings.Contains(lower, "network_security_config"):
			rep.NetworkConfigXML = true
		case lower == "androidmanifest.xml" || lower == "base/manifest/androidmanifest.xml":
			if raw, err := readZipEntry(f, 4<<20); err == nil {
				collectManifestStrings(raw, perms, urls, schemes)
			}
		}
	}

	rep.Permissions = sortedKeys(perms, 80)
	rep.Endpoints = sortedKeys(urls, 80)
	rep.CustomSchemes = sortedKeys(schemes, 40)
	sort.Strings(rep.DEXFiles)
	sort.Strings(rep.NativeLibraries)
	return rep, nil
}

func readZipEntry(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, limit))
}

func collectManifestStrings(raw []byte, perms, urls, schemes map[string]bool) {
	// Binary AXML frequently stores UTF-16LE strings; extract both UTF-8/ASCII and UTF-16LE runs.
	collectStringsFromBytes(raw, perms, urls, schemes)
	if len(raw) >= 4 {
		var u16 []uint16
		for i := 0; i+1 < len(raw); i += 2 {
			v := binary.LittleEndian.Uint16(raw[i : i+2])
			if v >= 0x20 && v <= 0x7e {
				u16 = append(u16, v)
			} else {
				if len(u16) >= 6 {
					s := string(utf16.Decode(u16))
					matchAndroidIndicators(s, perms, urls, schemes)
				}
				u16 = u16[:0]
			}
		}
		if len(u16) >= 6 {
			matchAndroidIndicators(string(utf16.Decode(u16)), perms, urls, schemes)
		}
	}
}

func collectStringsFromBytes(raw []byte, perms, urls, schemes map[string]bool) {
	var buf bytes.Buffer
	for _, b := range raw {
		if b >= 0x20 && b <= 0x7e {
			buf.WriteByte(b)
		} else {
			if buf.Len() >= 6 && buf.Len() <= 240 {
				matchAndroidIndicators(buf.String(), perms, urls, schemes)
			}
			buf.Reset()
		}
	}
	if buf.Len() >= 6 && buf.Len() <= 240 {
		matchAndroidIndicators(buf.String(), perms, urls, schemes)
	}
}

func matchAndroidIndicators(s string, perms, urls, schemes map[string]bool) {
	for _, p := range apkPermRe.FindAllString(s, 4) {
		perms[p] = true
	}
	for _, u := range apkURLRe.FindAllString(s, 4) {
		if !strings.Contains(u, "schemas.android.com") {
			urls[u] = true
		}
	}
	for _, sc := range apkSchemeRe.FindAllString(s, 4) {
		low := strings.ToLower(sc)
		if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "file://") {
			schemes[sc] = true
		}
	}
}

func sortedKeys(m map[string]bool, capLimit int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	if len(out) > capLimit {
		out = out[:capLimit]
	}
	return out
}

func (s *Service) RegisterMCPTools(server *mcp.Server) {
	if s == nil || server == nil {
		return
	}
	server.RegisterTool(mcp.Tool{
		Name:             builtin.ToolIngestAndroidSurface,
		ShortDescription: "纯 Go 离线提取 Android APK/AAB 的权限清单、Native 库、网络配置与内嵌端点",
		Description:      "零外部依赖离线解析工作区内的 APK/AAB 包结构、二进制 AndroidManifest 字符串池、DEX 端点/自定义 Scheme 与签名条目。",
		Annotations:      map[string]bool{"readOnlyHint": true},
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": map[string]any{"type": "string"}},
			"required":   []string{"path"},
		},
	}, func(_ context.Context, args map[string]any) (*mcp.ToolResult, error) {
		p, _ := args["path"].(string)
		rep, err := s.AnalyzeAPK(p)
		if err != nil {
			return &mcp.ToolResult{IsError: true, Content: []mcp.Content{{Type: "text", Text: err.Error()}}}, nil
		}
		raw, _ := json.Marshal(rep)
		return &mcp.ToolResult{Content: []mcp.Content{{Type: "text", Text: string(raw)}}}, nil
	})
}
