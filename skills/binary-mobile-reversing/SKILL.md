---
name: binary-mobile-reversing
description: >-
  APK/EXE/binaries: UniApp/DCloud/Flutter reversing, certificate pinning bypass, exported components, memory-corruption exploit chains, IoT firmware. Use when reversing APK/EXE, UniApp/Flutter, native .so, or memory-corruption exploits.
metadata:
  tags: [penetration-testing, red-team]
---

## APK / EXE / Binary Reversing

```
=== APK/EXE/Binaries ===
APK: apktool d / jadx | Manifest check exported components/deeplink/debuggable | rg hardcoded keys+API addresses | .so strings/Ghidra | frida/objection dynamic analysis
🚨UniApp/DCloud APK reversing (H5 hybrid apps; all business logic is in JS, not DEX):
  Identify: __UNI__XXXXXXX + assets/apps/ + uni-jsframework.js (NOT Flutter, no libapp.so) | manifest.json contains "uni-app" field
  Core files: assets/apps/__UNI__XXX/www/app-service.js (800KB+ obfuscated JS = all business logic) | jadx only sees the shell (native plugin registration); real logic is in JS
  JS deobfuscation (RC4+string array rotation): extract a0G() large array (10000+ elements) + a0m(idx,key) decode function (base64→RC4) + rotation IIFE → assemble executable JS → node batch decode → JSON dictionary (offset→plaintext)
    🔴Trap: the rotation IIFE may end with a comma (not a semicolon! it's part of a larger expression) → node reports "Unexpected token" → extract according to the actual terminator
  Encrypted config zlsioh.dat/dcloud3.dat: header (96B offset table: off40=block1 decompression/44=compression/60=block2 offset/64=block2 size/80=block3 offset) + block1 (zlib→DEX) + block2 (encrypted, contains API domain list ← critical, needs .so decryption) + block3 (zlib→AndroidX class mapping)
    zlib magic 78DA = unencrypted, decompress directly | no magic = encrypted block (key in .so .rodata/assembly immediates)
  .so string deobfuscation: extract even-position characters → reverse (e.g. "mAojcl.dubdFiHaebP.nwywfwb" → "www.baidu.com") | strings -n8 lib*.so to find long strings containing dots
  ⚠️Traps: x-delimited IP strings in .so (e.g. "x111.230.69.120x118.126.105.164") = DCloud HTTPDNS nodes (not API backends! 140.205.11.x=Alibaba Cloud DNS, 111.230/118.126/106.52/42.193=Tencent Cloud) | resources.arsc errors are intentional anti-decompilation protection (does not affect jadx) | assets fake PNGs (1-8px) = integrity check, not data | fcapp.run is only an APK download proxy
  Key API variables: $apiHost/$opHost (set dynamically at runtime, not hardcoded)/urlList/checkAvailableDomainList (HEAD domain/favicon.ico to test connectivity, 200-399=available)
  High-value endpoints: /app_init /user/gustRegister (guest registration without verification) /user/getOssSts (OSS temporary credentials!) /uploadFile2
  Config: manifest.json (appId/version/nativePlugins→wrs-httpserver=embedded HTTP server!) | supplierconfig.json (vivo/xiaomi/huawei/oppo appid) | dcloud_uniplugins.json (plugin manifest)
  ChengZi SDK (ChengZi site builder): init3 interface returns XOR single-byte (key=0x96, see chengzi_decrypt.py) encrypted JSON → decrypt to get the real APK download link (fu field) + channel code
  Domain fallback: when $apiHost cannot be obtained statically → Android emulator (Waydroid/AVD) + tcpdump/mitmproxy to capture runtime DNS
  See: references/uniapp-apk-reverse-engineering.md, references/uniapp-apk-reversing.md, scripts/js_rc4_deobfuscate.js, scripts/chengzi_decrypt.py
🚨Flutter APK fast reversing (no unpacking needed): hardening (MogoSec/Bangcle/360) protects the DEX layer, but Flutter's lib/arm64-v8a/libapp.so (Dart AOT) is usually not encrypted
  strings -n8 libapp.so|grep 'https\?://' → all hardcoded URLs/API domains/S3 addresses/CDNs
  strings -n8 libapp.so|grep -E '^/' → API path matrix (/Member/Login, /Web/VideoList, /BBS/GetSTSToken, etc.)
  strings -n8 libapp.so|grep -iE 'key|secret|token|aws|bucket' → credential/key leaks
  assets/config_*.xml + assets/data_*.dat → encrypted config (may contain domains/API addresses) | .DS_Store → macOS developer info leak | assets/xinstall* → channel tracking SDK
🚨Native .so string deobfuscation (common patterns): obfuscated strings live in .rodata
  Common patterns: even-position character extraction+reversal (e.g. "mAojcl.dubdFiHaebP..." → take even positions → reverse = plaintext domain) | XOR constant | RC4+base64
  Identify: strings -n8 lib*.so to find 16-byte equal-length strings (AES key/IV)/strings containing dots (domains)/x-delimited IP strings (HTTPDNS) | nm --dynamic to find obfuscated exported symbols (16-char random upper/lowercase)
  Verify: known string ("classes.dex"/"io.dcloud.application") against obfuscated version → derive the algorithm → batch decode
🚨Mobile general (regular apps other than UniApp/Flutter):
  Certificate pinning bypass (HTTPS capture): objection android sslpinning disable | frida universal-unpinning | patch smali to remove pinning and repackage
  Exported component privilege escalation: Activities/Services/Providers/Receivers with Manifest exported=true → drozer/adb am start for cross-app invocation | ContentProvider SQLi/path traversal
  Deeplink hijacking: scheme:// without validation → WebView loads arbitrary URLs (XSS/file read) | params enter intent → component hijacking
  Insecure storage: /data/data/pkg/ (shared_prefs plaintext tokens/unencrypted db/logcat leaks) | world-readable sdcard
  WebView: addJavascriptInterface(<4.2 RCE)/file:// local file read/setAllowFileAccess | Static: MobSF one-shot | iOS: decrypt app (frida-ios-dump)+Ghidra inspect Mach-O+objection dynamic
EXE/PE: file/strings | Ghidra/IDA decompile to find hardcoded/encryption/network logic | x64dbg dynamic debugging | Vulnerabilities: overflow/format string/UAF/DLL hijacking
🚨Memory-corruption exploit chain (crash→RCE): checksec check protections → determine primitive (stack overflow/UAF/format string=arbitrary read/write)
  → info leak to bypass ASLR → ROP chain (ROPgadget/pwntools ret2libc) → heap exploitation (tcache poison/__free_hook hijack)
  → arbitrary write to GOT/hook/vtable/exit_funcs → control-flow hijack | IoT firmware: binwalk -Me extraction+qemu-user debugging (weak protections often allow direct stack overflow)
```
