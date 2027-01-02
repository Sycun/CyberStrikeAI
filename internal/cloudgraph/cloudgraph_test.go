package cloudgraph

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCloudGraphKubernetesAndAWSAdminEscalationPaths(t *testing.T) {
	root := t.TempDir()
	k8sYAML := `apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: secret-reader
rules:
  - apiGroups: [""]
    resources: ["secrets"]
    verbs: ["get", "list"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: ci-runner-binding
subjects:
  - kind: ServiceAccount
    name: ci-runner
    namespace: build
roleRef:
  kind: ClusterRole
  name: secret-reader
  apiGroup: rbac.authorization.k8s.io
`
	awsJSON := `{
  "RoleDetailList": [
    {
      "Arn": "arn:aws:iam::123456789012:role/DeployRole",
      "RoleName": "DeployRole",
      "AssumeRolePolicyDocument": {
        "Statement": [
          {"Effect": "Allow", "Principal": {"AWS": "arn:aws:iam::123456789012:user/dev-alice"}}
        ]
      },
      "AttachedManagedPolicies": [
        {"PolicyName": "AdministratorAccess"}
      ]
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(root, "rbac.yaml"), []byte(k8sYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "iam.json"), []byte(awsJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewService(func() []string { return []string{root} })
	g, err := svc.LoadGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	k8sPaths := g.ShortestAdminPaths("kubernetes")
	if len(k8sPaths) == 0 {
		t.Fatalf("expected Kubernetes escalation path for ci-runner, got none")
	}
	awsPaths := g.ShortestAdminPaths("aws")
	if len(awsPaths) == 0 {
		t.Fatalf("expected AWS AssumeRole -> AdministratorAccess path, got none")
	}
}
