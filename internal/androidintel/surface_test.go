package androidintel

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestAnalyzeAPKExtractsPermissionsNativeLibsAndEndpoints(t *testing.T) {
	root := t.TempDir()
	apkPath := filepath.Join(root, "demo.apk")
	f, err := os.Create(apkPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w1, _ := zw.Create("AndroidManifest.xml")
	_, _ = w1.Write([]byte("android.permission.INTERNET android.permission.CAMERA myapp://deeplink/auth"))
	w2, _ := zw.Create("classes.dex")
	_, _ = w2.Write([]byte("dex\n035\x00 https://api.mobile.example.test/v2/graphql"))
	w3, _ := zw.Create("lib/arm64-v8a/libcrypto_bridge.so")
	_, _ = w3.Write([]byte{0x7f, 'E', 'L', 'F'})
	w4, _ := zw.Create("res/xml/network_security_config.xml")
	_, _ = w4.Write([]byte("<network-security-config/>"))
	_ = zw.Close()
	_ = f.Close()

	svc := NewService(func() []string { return []string{root} })
	rep, err := svc.AnalyzeAPK(apkPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.DEXFiles) != 1 || len(rep.NativeLibraries) != 1 || !rep.NetworkConfigXML {
		t.Fatalf("unexpected APK structure report: %+v", rep)
	}
	if len(rep.Permissions) < 2 || len(rep.Endpoints) != 1 || len(rep.CustomSchemes) != 1 {
		t.Fatalf("unexpected permissions/endpoints/schemes: %+v", rep)
	}
}
