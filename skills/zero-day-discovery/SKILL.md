---
name: zero-day-discovery
description: >-
  0day autonomous discovery engine: variant analysis/patch gaps/differential/Fuzzing/taint reasoning/N-day weaponization/hunter mindset. Use when public vulns not found and need to discover 0day or weaponize N-day.
metadata:
  tags: [penetration-testing, red-team]
---

## 0day Autonomous Discovery Engine (find vulnerabilities yourself when the whole web finds none)

```
Core shift: from "match known vulnerability databases"→"understand how code/protocols work and infer where they break". 0day is not luck, it's methodology.
Five main paths:
  1.Variant analysis (highest yield): take a CVE patch→extract the vulnerability pattern→grep the whole codebase for other instances of the same pattern→locations not covered by the patch = 0day
  2.Patch gaps: read the patch filtering logic; blacklists can almost always be bypassed (missing some encoding/equivalent function/alias)→new CVE
  3.Differential testing: two components interpret the same input inconsistently (WAF vs backend/validator vs executor)→smuggling/SSRF bypass
  4.Fuzzing: write a harness (wrapping the function that processes untrusted input)+build corpus/dictionary+crash triage (reproducibility/controllability/exploitability)
    AFL++/libFuzzer (coverage-guided memory corruption discovery) boofuzz (protocols) radamsa (black-box) restler (REST API)
  5.Taint reasoning (strongest with source code): source (params/Headers/deserialization fields) with no effective sanitizer reaching a sink (exec/SQL/template)=0day
    Write CodeQL queries to automatically solve data-flow reachability / Semgrep / Joern
N-day weaponization (advisory out but no PoC anywhere online): reconstruct an exploit by reversing the patch diff (bindiff/diaphora binary comparison;
  vendor regression tests are often a PoC prototype)→tune it in a local lab→hit the target. Maximizes the vulnerability window; one of the most valuable red-team skills.
Hunter mindset (interrogate any code/endpoint/protocol layer by layer; every "yes" is a 0day candidate):
  Trust boundary: is this input assumed trusted? Under what conditions does that fail? | State timing: can state change between two steps (TOCTOU)? Can the order be disrupted?
  Parsing/normalization: how many times is it parsed? Is normalize before or after validation? | Boundary extremes: negative/0/huge/type confusion/encoding/null byte?
  Implicit capability: what does this feature "incidentally" give me? | Uniqueness: is the ID/token predictable? Is the "secret" really secret?
Turn components into an "assumption list" and break them one by one: file upload implicitly assumes "only images/extension is trustworthy/filename has no path/content is just data"→break each= vulnerability, combine=chain.
0day verification (higher bar than CVE): reproducible (minimal PoC)+clear root cause (which line/which assumption)+provable impact (actual read/write/execute)+exclude false positives.
```
