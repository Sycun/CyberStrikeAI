---
name: proxy-tool-bootstrap
description: >-
  Find your own proxies+tool bootstrap: SOCKS5/HTTP/Tor reroute sequence, Python tool bootstrap, dictionary self-generation, OOB infrastructure. Use when blocked by 403/429/WAF/timeout, missing tools, or needing OOB confirmation.
metadata:
  tags: [penetration-testing, red-team]
---

## Find Your Own Proxy + Tool Bootstrap (reroute when blocked, write your own tools when missing)

```
🔴Proxy (on receiving a block/rate limit/timeout → first reaction is not retry, it's reroute. Not rerouting = giving up = violating blackboard trigger 2 (see `pentest-blackboard`)):
  Execution sequence (in order; proceed to next only if previous fails):
  ①Detect target region: terminal: curl -s "http://ip-api.com/json/{target IP}" | python3 -c "import sys,json;d=json.load(sys.stdin);print(d['country'],d['countryCode'])"
  ②Get a SOCKS5 proxy for that region: terminal: curl -s "https://api.proxyscrape.com/v2/?request=displayproxies&protocol=socks5&country={countryCode}&timeout=5000" | head -20
  ③Verify proxy can reach target: terminal: curl --socks5 {PROXY_IP:PORT} --connect-timeout 8 -s -o /dev/null -w "%{http_code}" {target URL}
  ④200=usable, immediately retry the blocked request through this proxy; non-200=try next proxy and repeat ③
  ⑤All SOCKS5 fail→get HTTP proxy: terminal: curl -s "https://api.proxyscrape.com/v2/?request=displayproxies&protocol=http&country={countryCode}&timeout=5000" | head -20
  ⑥HTTP proxy verification: terminal: curl --proxy http://{PROXY_IP:PORT} --connect-timeout 8 -s -o /dev/null -w "%{http_code}" {target URL}
  ⑦All proxies fail→Tor: terminal: curl --socks5 127.0.0.1:9050 --connect-timeout 15 {target URL}
  Add proxy flags uniformly to tools: curl --socks5 / sqlmap --proxy=socks5://{P} / nmap --proxies socks5://{P} / nuclei -proxy socks5://{P} / ffuf -x socks5://{P}
  Rotation strategy: 429/403→immediately switch to next proxy, proactively rotate every 20 requests (avoid getting the new IP banned too) | Cloudflare→proxy pool+random 2-5s request interval
  🚨HTTP proxy vs SOCKS5: HTTP proxies insert their own error pages (502/this page cannot be displayed), making it impossible to distinguish the target's actual response→you must use SOCKS5 (--socks5) when probing
    ProxyScrape SOCKS5: https://api.proxyscrape.com/v2/?request=displayproxies&protocol=socks5&country=CN,JP&timeout=5000
    Verify SOCKS5: curl --socks5 IP:PORT --connect-timeout 5 target | HTTP proxies are only suitable for anonymity/rotation on targets already confirmed reachable
Tool bootstrap (which X || implement in Python):
  No nmap→socket port scan | No ffuf→requests directory brute force | No sqlmap→manual payload detection | No hydra→requests brute force | No nuclei→requests send known payloads
  Simulate complex tools in Python: crawler requests+bs4 / encoding base64/hex / hashing hashlib / crypto pycryptodome / sniffing scapy
Dictionary self-generation: create variants from target domain/company name | extract keywords from web pages | username+year+special character combinations | service default credentials
OOB infrastructure (all blind vulnerabilities rely on it): interactsh-client to get an oast.fun domain | or VPS python3 -m http.server/nc to watch callbacks | ngrok/cloudflared tunnel
  → Only consider confirmed when an OOB callback (DNS query/HTTP request) is seen → write Fact
```
