---
name: cloud-attack-methods
description: >-
  Cloud attacks: metadata API, S3/K8s, AWS/Azure/GCP identity privilege escalation, MinIO matrix, Alibaba Cloud FC, ChengZi SDK decryption. Use when attacking cloud metadata, IAM, K8s, MinIO, Aliyun FC, or cloud post-ex.
metadata:
  tags: [penetration-testing, red-team]
---

## Cloud Attack Methods

```
=== Cloud ===
Metadata API: AWS 169.254.169.254/latest/meta-data/iam/ | Azure -H Metadata:true | GCP metadata.google.internal | Alibaba Cloud 100.100.100.200
Object storage: aws s3 ls --no-sign-request | K8s: /var/run/secrets/.../token → api/v1 to get secrets/exec pods → cluster-admin
🚨Cloud identity attacks (privilege escalation and lateral movement after obtaining a key/token):
  AWS: enumerate-iam/cloudfox/ScoutSuite to enumerate permissions → pacu automatically finds privesc (iam:PassRole+lambda/ec2/glue and 18+ other paths) | STS AssumeRole cross-account | steal keys from Lambda environment variables
  Azure/Entra: roadtools (roadrecon dump tenant)/AADInternals | device code/refresh token | Managed Identity IMDS token theft | Automation Runbook RCE | Key Vault secret read
  Entra post-exploitation: GraphRunner (Graph API enumeration/search mail/add backdoor App) | add credentials to service principal (stealthy persistence) | dynamic group abuse | PRT theft for lateral movement
  GCP: service account token (metadata) | serviceAccountTokenCreator/actAs privilege escalation | gcloud enumeration
🚨K8s deep dive (with cluster network/pod access): kubelet 10250 unauthenticated (/pods list, /exec into any container) | etcd 2379 unauthenticated read of all secrets | API Server anonymous | RBAC over-privileged SA (kubectl auth can-i --list) | privileged pod mounts host for escape | cloud K8s steal node identity → IMDS
🚨MinIO attack matrix:
  Fingerprint: Server: MinIO | /minio/health/live → 200 (empty body) | /minio/health/cluster → 200 | 9000 (API)+9001 (Console)
  Console brute force: POST http://IP:9001/api/v1/login body={"accessKey":"minioadmin","secretKey":"minioadmin"} | 403="invalid Login"
  STS API: POST /?Action=AssumeRoleWithWebIdentity&Version=2011-06-15&WebIdentityToken=JWT → requires JWT provider configuration
  CVE-2023-28432: POST /minio/health/cluster?verify (info leak, returns environment variables containing MINIO_SECRET_KEY)
  CVE-2023-28434: path traversal /bucket/..%2F..%2Fetc/passwd → XMinioInvalidResourceName (not usable once patched)
  Anonymous access: GET /bucket-name/ → ListBucket (200)=anonymous read | PUT /bucket/file → AccessDenied (403)=anonymous write denied
  Upload bypass: application layer sign verification validates dir parameter but doesn't check it → can write to any bucket (sign only validates cid+et+og, not dir)
  Extension bypass: .jsp;.jpg / .jsp%00.jpg bypass application blacklist, but MinIO stores them as static files (image/jpeg) and does not execute them
🚨Alibaba Cloud FC functions (fcapp.run) enumeration:
  Identify: URL contains *.cn-{region}.fcapp.run → Alibaba Cloud Function Compute (Serverless)
  Fingerprint: POST returns "unauthorized method 'POST'" (405) = only accepts GET | 200+{"code":200,"msg":"Forbidden"} = path exists but missing parameters
  Exploit: GET /{path}/{id}.html → 302 redirect leaks real CDN domain + auth_key signed URL (exposes CDN domain/bucket structure/signing algorithm)
  Enumerate: different path prefixes correspond to different APPs (/mkzavakx/ vs /kpqwbcoq/) | invalid ID → 302 to qzone.qq.com/404.html (fallback)
  Path traversal: FC normalizes correctly (../ has no effect), but different function paths can be enumerated
  CDN auth_key (Kunlun CDN kunlunaq.com): format=timestamp-rand-uid-md5(uri-timestamp-rand-uid-privatekey) → cracking requires privatekey | x-tengine-error exposes "denied by req auth"
  FC→CDN chain: FC function generates signed URL → kunlun/kijwsks.com CDN download | referer spoofs Baidu (mo.baidu.com)
🚨ChengZi site builder (ChengZi SDK) decryption:
  Init: POST https://random.d3504.cn/init3 body={appkey,channelCode,...} → encrypted response (base64)
  Decrypt: single-byte XOR key=0x96 → JSON (channelCode/fu download URL/csu tracking URL/ph installer hash)
  d3504.cn is behind Cloudflare+Alibaba Cloud DDoS protection (aliyunddos)+Kunlun CDN (kunlunaq.com) → multi-layer protection
  Key: fu field = real APK download FC function URL (may be in a different region from the landing page!) | csu = click tracking callback URL
```
