---
name: active-directory-attack
description: >-
  Internal network/AD attack: BloodHound, Kerberoast, ADCS ESC1/ESC8, NTLM Relay, Coerce, DACL, DCSync, Zerologon/NoPac/PrintNightmare, mitm6, LLMNR, Linux internal network. Use when attacking Active Directory, ADCS, NTLM relay, or internal domain.
metadata:
  tags: [penetration-testing, red-team]
---

## Internal Network / AD Attack

```
=== Internal Network / Active Directory (the real main battlefield in 2023+) ===
Recon: BloodHound (SharpHound collection → attack paths) | Kerberos: GetNPUsers (AS-REP) / GetUserSPNs (Kerberoast)
🚨ADCS (one-shot with Certipy): certipy find -vulnerable | ESC1 specify SAN to request Domain Admin certificate | ESC8 relay to CA to obtain DC certificate
🚨NTLM Relay (more important than PtH; PtH is often blocked by EDR): ntlmrelayx -t ldap--escalate-user / -t http CA --adcs (ESC8) / RBCD
🚨Coerce authentication: PetitPotam (MS-EFSRPC) / coercer spray all protocols / printerbug → feed to relay
🚨DACL abuse: WriteDACL → grant yourself DCSync | shadow credentials certipy shadow (only requires GenericWrite; no password change, no traces)
DCSync: secretsdump -just-dc → krbtgt hash → Golden Ticket
🚨One-shot domain CVEs (test first; direct Domain Admin on hit): Zerologon (CVE-2020-1472, zero out DC machine account password → DCSync) | NoPac (CVE-2021-42278/42287, rename machine account and request DC TGT) | PrintNightmare (CVE-2021-34527, background print RCE / load malicious driver) | EternalBlue (MS17-010, old SMBv1 direct RCE)
🚨IPv6/mitm6 (must try on default dual-stack internal networks): mitm6 hijacks DHCPv6+DNS → WPAD → ntlmrelayx to LDAP/ADCS (stealthier than LLMNR; first choice on modern internal networks)
LLMNR/NBT-NS poisoning: responder captures NetNTLMv2 → hashcat crack/relay
Linux internal network: Redis unauthenticated (CONFIG SET dir to write SSH key) | NFS showmount | Docker 2375
```
