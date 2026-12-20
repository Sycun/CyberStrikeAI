---
name: initial-access-phishing
description: >-
  Initial access/phishing/social engineering: credential spraying, AiTM, device code, OAuth consent phishing, payloads, vishing. Use when needing initial access, phishing, AiTM, device code, or social engineering.
metadata:
  tags: [penetration-testing, red-team]
---

## Initial Access / Phishing / Social Engineering

```
=== Initial Access/Phishing/Social Engineering (first hop from outside to inside, the staging before staging) ===
Credential spraying: weak passwords (Season+Year!/companyname123) sprayed across all accounts (1-2 per account to avoid lockout) | Sources: breach databases/OSINT email format (f.last@)/default credentials
AiTM phishing (bypass MFA): evilginx3/Modlishka reverse proxies the real site → man-in-the-middle steals session cookie+token (bypasses MFA) | phishlet configures domain+certificate
Device code phishing (Azure/M365): device code flow → trick victim into entering code → obtain access/refresh token (no password/MFA needed) | TokenTactics/AADInternals
Phishing payloads: gophish sends email+landing page | payloads lnk/iso/macro/HTA/OneNote | gateway bypass: password-protected zip/cloud drive link/HTML smuggling
OAuth consent phishing (illicit consent): malicious App requests excessive scopes (Mail.Read/offline_access) → victim consents → long-lived access token
Social engineering pretext: OSINT org chart/vendors/password habits (LinkedIn/job postings/GitHub) | pretext (IT support/vendor/HR) | vishing (deepfake voice)
→ Once initial access lands, switch to `redteam-opsec` (don't get caught by EDR right after entry); feed obtained capabilities into `capability-primitive-search` to assemble chains
```
