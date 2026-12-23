package teardown

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"
)

const (
	platformPrefix   = "urn:pulumi:dev::talos-az-lab-platform::"
	platformRoot     = platformPrefix + "pulumi:pulumi:Stack::talos-az-lab-platform-dev"
	platformProvider = platformPrefix + "pulumi:providers:kubernetes::private-cluster"
	platformRelease  = platformPrefix + "kubernetes:helm.sh/v3:Release::cilium"
)

func kubernetesCA(raw []byte) ([]byte, error) {
	var state struct {
		Deployment struct {
			Resources []struct {
				URN     string `json:"urn"`
				Outputs struct {
					MachineSecrets struct {
						Plaintext string `json:"plaintext"`
					} `json:"machineSecrets"`
				} `json:"outputs"`
			} `json:"resources"`
		} `json:"deployment"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, errors.New("cannot inspect decrypted Talos PKI")
	}
	for _, resource := range state.Deployment.Resources {
		if resource.URN != urnPrefix+"talos:index/machineSecrets:MachineSecrets::cluster-secrets" {
			continue
		}
		var secrets struct {
			Certs struct {
				K8s struct {
					Cert string `json:"cert"`
				} `json:"k8s"`
			} `json:"certs"`
		}
		if err := json.Unmarshal([]byte(resource.Outputs.MachineSecrets.Plaintext), &secrets); err != nil {
			return nil, errors.New("cannot decode Talos Kubernetes CA")
		}
		cert, err := base64.StdEncoding.DecodeString(secrets.Certs.K8s.Cert)
		if err != nil || len(cert) == 0 {
			return nil, errors.New("Talos Kubernetes CA is invalid")
		}
		return cert, nil
	}
	return nil, errors.New("Talos Kubernetes CA is missing")
}

func inspectPlatform(raw []byte, expectedCA []byte, endpoint string, requireUnprotected bool) (bool, bool, error) {
	var state struct {
		Deployment struct {
			Resources []struct {
				URN      string `json:"urn"`
				Type     string `json:"type"`
				Provider string `json:"provider"`
				Protect  bool   `json:"protect"`
				Delete   bool   `json:"delete"`
				Inputs   struct {
					Name       string `json:"name"`
					Namespace  string `json:"namespace"`
					Kubeconfig struct {
						Plaintext string `json:"plaintext"`
					} `json:"kubeconfig"`
				} `json:"inputs"`
			} `json:"resources"`
			PendingOperations []json.RawMessage `json:"pending_operations"`
		} `json:"deployment"`
	}
	if err := json.Unmarshal(raw, &state); err != nil || len(state.Deployment.Resources) == 0 ||
		len(state.Deployment.PendingOperations) != 0 {
		return false, false, errors.New("platform checkpoint is invalid or has pending operations")
	}
	provider, release, root := false, false, false
	for _, resource := range state.Deployment.Resources {
		if resource.Delete {
			return false, false, errors.New("platform checkpoint has a pending deletion")
		}
		switch resource.URN {
		case platformRoot:
			if root || resource.Type != "pulumi:pulumi:Stack" {
				return false, false, errors.New("platform stack root is unexpected")
			}
			root = true
		case platformProvider:
			if provider || resource.Type != "pulumi:providers:kubernetes" || resource.Protect {
				return false, false, errors.New("platform provider is unexpected")
			}
			provider = true
			var kubeconfig string
			if err := json.Unmarshal([]byte(resource.Inputs.Kubeconfig.Plaintext), &kubeconfig); err != nil {
				return false, false, errors.New("cannot decrypt platform kubeconfig")
			}
			var parsed struct {
				Clusters []struct {
					Cluster struct {
						Server                   string `yaml:"server"`
						CertificateAuthorityData string `yaml:"certificate-authority-data"`
					} `yaml:"cluster"`
				} `yaml:"clusters"`
			}
			if err := yaml.Unmarshal([]byte(kubeconfig), &parsed); err != nil || len(parsed.Clusters) != 1 {
				return false, false, errors.New("platform kubeconfig is invalid")
			}
			ca, err := base64.StdEncoding.DecodeString(parsed.Clusters[0].Cluster.CertificateAuthorityData)
			if err != nil || !bytes.Equal(ca, expectedCA) || parsed.Clusters[0].Cluster.Server != endpoint {
				return false, false, errors.New("platform state does not belong to the target cluster")
			}
		case platformRelease:
			if release || resource.Type != "kubernetes:helm.sh/v3:Release" ||
				resource.Inputs.Name != "cilium" || resource.Inputs.Namespace != "kube-system" ||
				len(resource.Provider) <= len(platformProvider)+2 ||
				resource.Provider[:len(platformProvider)+2] != platformProvider+"::" {
				return false, false, errors.New("platform release is unexpected")
			}
			if requireUnprotected && resource.Protect {
				return false, false, errors.New("platform release is protected; operator action is required")
			}
			release = true
		default:
			return false, false, fmt.Errorf("platform checkpoint contains an unexpected resource type %q", resource.Type)
		}
	}
	if !root || (release && !provider) {
		return false, false, errors.New("platform checkpoint is incomplete")
	}
	return provider, release, nil
}
