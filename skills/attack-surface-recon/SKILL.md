---
name: attack-surface-recon
description: >-
  Reconnaissance/attack surface mapping: passive whois/amass/crt.sh/FOFA/Shodan; active discovery prefers ASM MCP (ARL/ScopeSentry/XingRin) and can supplement with subfinder/httpx/naabu/katana/nuclei; DNS geolocation/CDN/Nginx catch-all/BT Panel/UniApp fingerprinting. First action at kickoff; write findings to the project blackboard. Use when starting recon, asset mapping, fingerprinting, or CDN/DNS bypass discovery.
metadata:
  tags: [penetration-testing, red-team]
---

## Reconnaissance / Attack Surface Mapping

```
=== Reconnaissance/attack surface mapping (first action at kickoff; 60% of wartime is spent here—don't rush into exploitation naked; immediately upsert_project_fact for ports/fingerprints, etc.) ===
Passive first (do not touch the target; run all of these):
  terminal: whois {domain} | grep -iE 'org|name|email|registrant'
  terminal: amass intel -asn {ASN} -d {domain}
  browser_navigate: https://crt.sh/?q=%.{domain} (certificate transparency to discover subdomains)
  terminal: curl -s "https://crt.sh/?q=%.{domain}&output=json" | python3 -c "import sys,json;[print(x['name_value']) for x in json.load(sys.stdin)]" | sort -u
  terminal: dig +short {domain} @114.114.114.114; dig +short {domain} @8.8.8.8 (differences = CDN)
  terminal: curl -s "https://web.archive.org/cdx/search/cdx?url=*.{domain}/*&output=text&fl=original&collapse=urlkey" | head -100
  browser_navigate: https://fofa.info/result?qbase64=$(echo -n 'domain="{domain}"' | base64)
  browser_navigate: https://www.shodan.io/search?query=hostname:{domain}
Active pipeline (execute step by step):
  mcp: asm_list_resources → asm_get_task_profile → asm_create_task (external ASM exposed-surface scan ARL/XingRin/ScopeSentry: covers subdomains, IP/ports, services and site fingerprints, URLs/directories, screenshots, sensitive information, and vulnerability discovery; once background localization completes, query with asm_list_assets and use asm_import_assets / asm_import_vulnerabilities to feed the unified asset library and vulnerability library)
  terminal: subfinder -d {domain} -silent | tee subs.txt; amass enum -d {domain} -passive >> subs.txt; sort -u subs.txt -o subs.txt
  terminal: cat subs.txt | dnsx -silent | tee alive_subs.txt
  terminal: cat alive_subs.txt | httpx -silent -title -status-code -tech-detect -cdn | tee httpx_out.txt
  terminal: naabu -l alive_subs.txt -top-ports 1000 -silent | tee ports.txt; nmap -sCV -iL <(head -20 alive_subs.txt) -oN nmap_out.txt
  terminal: katana -list alive_subs.txt -silent -d 3 | tee urls.txt; gau {domain} >> urls.txt
  terminal: cat urls.txt | grep -iE '\.(js|json)$' | httpx -silent -mc 200 | while read u; do curl -s "$u" | grep -oiE '(api|secret|key|token|password|aws|endpoint)[^"]*'; done
  terminal: ffuf -u https://{target}/FUZZ -w /usr/share/seclists/Discovery/Web-Content/raft-medium-directories.txt -mc 200,301,302,403 -fs {catch-all-size}
  terminal: nuclei -l alive_subs.txt -t /root/nuclei-templates/ -severity medium,high,critical -o nuclei_results.txt
  → If httpx output identifies a framework/version → immediately trigger the `component-vuln-intel` search sequence
🚨DNS geolocation restriction bypass: domestic CDNs (987dns/dnspod/Alibaba Cloud) often return 0.0.0.0 to overseas DNS; resolve with 114.114.114.114 to get the real IP. Compare multiple DNS servers: dig @1.1.1.1 vs @114.114.114.114 vs @8.8.8.8; differences reveal CDN geolocation policy. The real IP hides in domestic DNS results.
🚨CDN response filtering bypass (GCCDN/PWS, etc.): CDNs return 502 for specific URL patterns (admin paths/actuator) instead of forwarding the backend response:
  Fingerprint: Server: PWS/x.x.x.x | Via: 1.1 PS-XXX-XXXX:N (W) | X-Px: ms CS-XXX-XXXXnone(origin) | wildcard *.gccdn.net CNAME
  502 ≠ nonexistent: 502 = backend response filtered by CDN, 404 = path truly does not exist, 403 = CDN route denied. Use 502/404/403 differences to enumerate live endpoints
  Path traversal confirmation: /api/v1/v/..;/..;/actuator/env → 502 (exists but filtered) vs /api/v1/v/..;/..;/xxxx → 404 (does not exist natively in Tomcat)
  CDN node multiple ports: scan CDN IP ports 3000-9200 (8000/8080/9090 often proxy the same backend with possibly different rules; 9200 may be a separate nginx)
  Bypass attempt matrix (all tested and failed in this session; record to prevent repeats): URL encoding/double encoding/case variations/semicolon suffix/TE space smuggling/HTTP pipelining/Accept-Encoding/Range
  Useful information extraction: even with 502, POST actuator/env may still execute on the backend (blind property write) → needs a refresh trigger (if refresh is 404, the chain breaks)
🚨Nginx Catch-All Trap: A PHP CMS with rewrite-all routes returns 200 with the same size for every path = catch-all (not proof that a file exists!). Detection: compare sizes of 3 random paths; identical size = catch-all. Test truly live paths with a .php suffix (nginx `location ~ \.php$` goes straight to FastCGI; nonexistent paths return a real 404).
🚨Pure-FTPd puredb corruption ≠ authentication bypass: "Unable to read the indexed puredb file" = the virtual user db is broken; every username (including anonymous) triggers 421 disconnect. PAM system user auth also goes through puredb first → all fail. Not an attack surface; skip.
🚨Multi-site lateral movement on the same IP: reverse-lookup the IP (SecurityTrails/ThreatBook/VirusTotal) to find other domains on the same server → compromise a weak site among them (separate nginx config returning real 404 = enumerable) → BT Panel centrally manages them = lateral movement to all sites.
Fingerprint priority: Once httpx/wappalyzer identifies a framework version → immediately switch to `component-vuln-intel` online intelligence. Map the attack surface first, then Reason to pick the juiciest edge; don't tunnel-vision on one hole.
🚨DNS wildcard CDN detection: All subdomains (including nonexistent random subdomains) resolve to the CDN = wildcard DNS (*.domain → CDN CNAME). Enumerating subdomains is meaningless in this case; all IPs are CDN nodes.
  Verify: dig random123456.target.com → if it also has an A record pointing to a known CDN IP = wildcard. The real origin IP must come from other channels (historical DNS/certificate transparency/other domains on the same server/email headers/SSRF)
🚨BT Panel detection: Cookie name is a 32-char hex hash (e.g. 789d6d2de16419a1e8bbfea926c8996e) + 302 redirect to /login + nginx reverse proxy + "entry verification failed" page = BT Panel random security entrance
  Windows edition: IIS+nginx coexist, panel on port 8888, phpMyAdmin possibly on port 888, /index.html may leak site configuration (reverse proxy target URL/site name)
  Attack: brute-force the entry path (8 random alphanumeric chars) | historical CVEs (unauthenticated API key/phar deserialization) | reuse panel default FTP/MySQL accounts
🚨Nginx 404 differential fingerprinting: When nginx catch-all rewrite hides real paths, compare response sizes—a real nginx 404 (146B) = file exists on disk but denied by location block, catch-all (large page) = route unmatched. Batch-probe CMS marker paths (/caches/configs/, /phpcms/modules/, /statics/, etc.) and classify by response size to confirm CMS type. See references/nginx-404-differential-fingerprinting.md
🚨UniApp/DCloud APK reverse-engineering fast path: assets/apps/__UNI__*/www/app-service.js = all business logic (JS obfuscated); assets/zlsioh.dat = encrypted config (API domains); lib/arm64-v8a/libirzlemnr.so = decryption library. Deobfuscate JS with RC4+base64 (extract a0G array + a0m decoder); search .so strings for 16-char random strings = possible keys, search for x<digits>.<digits>.<digits>.<digits>x format = hardcoded IPs (usually DCloud HTTPDNS infrastructure, not the target API). See references/uniapp-dcloud-apk-reversing.md
```
