---
name: redteam-opsec
description: >-
  OPSEC covert operations discipline: IP blacklist bypass, rate/timing, traffic obfuscation, minimal footprint, anti-forensics, progressive exposure. Use when maintaining stealth, bypassing IP bans, or planning covert red-team ops.
metadata:
  tags: [penetration-testing, red-team]
---

## OPSEC / Covert Operations Discipline (AV evasion / stability / stealth)

```
Core: getting in ≠ staying in. Once discovered, the operation is back to zero. Before every action ask "what does this step look like to defenders".
🚨IP blacklist bypass (try first after being banned): X-Forwarded-For: random IP (when the CDN trusts this header, bypasses application-layer blacklist directly; when it returns code:10010/blacklist, try XFF/X-Real-IP/CF-Connecting-IP/True-Client-IP one by one)
  Verify: normal request returns "blacklist"+your IP → adding XFF header returns normal 200 → include XFF on all subsequent requests
  Advanced: change XFF value every N requests (avoid getting the new IP banned) | some CDNs trust only the first XFF value, some trust the last
Rate and timing: throttle scanning (nuclei -rl / nmap -T2 --max-rate / ffuf -p delay) to avoid WAF bans+IDS threshold alerts | low frequency+random jitter for high-risk actions | avoid business peak hours and also late night (match the target's schedule to be least conspicuous)
Traffic obfuscation: blend in with normal business traffic (common UA/Referer/legitimate paths) | probe defenses before heavy weapons (process list/known EDR/SIEM agent signatures) → prefer silent techniques if present; only use automated mass exploitation when there is no monitoring
Minimal footprint: prefer in-memory execution without disk writes (DDexec/memfd/reflective loading) | webshell strong password+uncommon path+feature camouflage | tunnels over 443/DNS blending with common outbound traffic | delete tools after use (/dev/shm memory disk, leave no traces)
Anti-forensics: command history unset HISTFILE / set +o history | selectively delete your own log entries (truncating everything instead triggers alerts) | timestamps touch -r referencing neighboring files to preserve mtime | don't touch monitoring/audit services (stopping them is an alert)
Progressive exposure: passive recon (certificate transparency/passive DNS/search engines/asset engines)→confirm no strong monitoring→then active scanning→only finally exploitation and landing. Never actively touch the target for anything obtainable from public intelligence. At each escalation level ask "is it worth exposing".
> Stealth is not fastidiousness, it is a red team's survival capability. One reckless full-port full-speed scan can zero out the entire operation.
```
