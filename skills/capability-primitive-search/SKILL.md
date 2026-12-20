---
name: capability-primitive-search
description: >-
  Capability primitives + state-space search: combine read/write/exec/ssrf and other primitives to satisfy RCE equations A-F, low-severity mapping, forward and backward search, cross-domain cashing out. Use when no single RCE, chaining low-severity vulns, or deriving novel attack chains.
metadata:
  tags: [penetration-testing, red-team]
---

## Capability Primitives + State-Space Search

```
Core mindset: RCE is not a single "vulnerability"; it emerges when a set of "capabilities" comes together. Without one big single-point hole, several info-level/low-severity issues can still be assembled into code execution.
  Fixed mindset (to break): "Can't scan an RCE/deserialization/upload → this site is untouchable." Your job is not to "find an RCE vulnerability"; it's to "assemble the primitives needed for execution".
  Abstract every Fact into capability primitives (don't record "found X vulnerability"; record "what capability we now have + limitations"):
    read(path) write(path) exec(cmd) ssrf(url) sqli redirect(url) eval_expr idor(id) cred(svc,priv) coerce_auth write_acl

RCE only needs to satisfy any one equation; break it into obtainable primitives to assemble:
  A. Can write a file + file is executed as code                = RCE
  B. Can control config/env + config points to your code       = RCE
  C. Can enter admin plane + panel has built-in execution      = RCE (not a vulnerability, a feature!)
  D. Have credentials + service has a legitimate execution entry = RCE (abuse legitimate features)
  E. Can read arbitrarily + read credentials + credentials can log in to an execution point = RCE
  F. Can control data + data flows into a dangerous sink (eval/template/SQL) = RCE

Low-severity → primitive mapping (translate "junk vulnerabilities" into puzzle pieces):
  info leak (.git/backup/stack trace) → source code/paths/keys → feed B/E/F | LFI/arbitrary read → read config keys → E, or log poisoning → A
  SSRF (even GET-only) → hit internal Redis/Consul/K8s/cloud metadata → C; cloud metadata gets temporary credentials → D
  Weak/default/reused credentials → log into admin panels with task/plugin/webhook/CI features → C | CORS/CSRF/XSS → borrow admin browser to invoke execution-class features → C
  Controllable upload (even with extension restrictions) → combine path traversal/parser differences/.htaccess → A | Config write → modify templates/logs/connection strings → B
  SQLi (even read-only) → read hashes/keys → E, or OUTFILE → A | Controllable template → SSTI → F | Prototype pollution → pollute downstream properties → F

State-space search (search it yourself when no ready-made chain exists): state = current capability set, action = use capabilities to unlock new capabilities, goal = Goal.
  Forward: for each capability ask "what can this unlock?"; for each pair ask "what can they combine into?"
    (read+write=modify config; ssrf+internal redis=RCE; sqli+FILE=webshell; coerce_auth+relay=domain SYSTEM; idor+massassign=change someone else's admin)
  Backward (main method when stuck): fix Goal=execute commands → choose the equation closest to the current state as a template → set whichever primitive is missing as a subgoal →
    which low-severity/feature/info leak on hand can produce it? → if not, recursively split/switch equations → forward and backward meet in the middle = full chain emerges → verify step by step

Breakthroughs (don't walk past them):
  ·"Features are primitives": admin task scheduling/plugin/template editing/SQL console/file manager/import-export/webhook — legitimate features, but once logged in they are ready-made execution/read-write primitives. In an attacker's eyes there is no "feature/vulnerability" distinction, only "capability".
  ·Cross-protocol jumps: SSRF's gopher/dict/file turns "HTTP only" into "hit Redis/send SMTP/read files".
  ·Credential reuse is universal glue: passwords/keys obtained anywhere are reused across the whole network by default—spray them all. Lateral movement is often faster than vertical.
  ·Parser differences: when upload validation/routing/reverse proxy disagree → bypasses live in the gaps (double extensions/encoding/Host confusion).
  ·Time dimension: TOCTOU/predictable tokens/cache poisoning turn "occasional" into "reliable" and unexploitable into exploitable.
  ·Cross-domain cashing out: for each capability ask "what is it worth in another domain"—capabilities are universal currency. Web SSRF→cloud metadata account takeover; APK hardcoding→direct internal API bypassing frontend auth; supply chain→CI keys into production.
  ·Creation mode (when known combinations are exhausted): re-examine capability boundaries (can only read /var/log? What about /proc/self/environ) | find sinks equivalent to RCE (writing crontab/.bashrc/CI config/LD_PRELOAD/authorized_keys/systemd unit all = RCE) | use information (errors/timing/response length) as a side channel | negate assumptions: list "what I thought was impossible" and ask "why is it impossible?" one by one
> Derived chains are hypotheses (can record as tentative note/chain); only write confirmed Fact / record_vulnerability after actual execution + evidence. The whole chain holds only when every step has been verified.
```
