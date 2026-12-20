---
name: source-code-hunting
description: >-
  Source code hunting: .git leaks, dangerous function grep, JS RC4 deobfuscation, semgrep/CodeQL, trufflehog, patch diff, supply chain/CI. Use when hunting source leaks, secrets, JS deobfuscation, or supply-chain issues.
metadata:
  tags: [penetration-testing, red-team]
---

## Source Code Hunting

```
=== Source Code Hunting ===
.git leak: git-dumper → git log -p --all (deleted sensitive files) | .svn/.DS_Store/composer.lock
Dangerous function grep: exec/system/eval/unserialize/pickle.loads/render/curl_exec + hardcoded keys (sk-/ghp_/BEGIN RSA)
JS obfuscation cracking (RC4+base64 string array pattern): 1) extract the string array (var a0G=[...]) 2) find the decode function (a0m(idx,key)→RC4 decrypt+base64) 3) find the rotation IIFE (target offset) 4) rebuild the decoder in Node.js and batch-decode all strings → get plaintext variable names/API paths/config
  UniApp traits: app-service.js (business logic, often 800KB+ obfuscated) + zlsioh.dat (encrypted config, decrypted by native .so) + dcloud_uniplugins.json (plugin manifest)
Static scanning: semgrep --config=auto quick scan / CodeQL build database and write queries (taint solving+variant analysis methodology see `zero-day-discovery`)
Secrets deep dive: trufflehog/gitleaks scan full git history+docker image layers+npm/PyPI tarballs+frontend bundles (--only-verified distinguishes live/dead keys)
Framework Patch Diff: clone before/after versions and diff → what was fixed = where the vulnerability is | Dependency chain: composer.json/npm audit/pip-audit
Supply chain/CI: dependency confusion (claim internal package names on public registries) | GHA command injection ${{github.event.issue.title}} | self-hosted runner takeover | .npmrc/.pypirc credentials
```
