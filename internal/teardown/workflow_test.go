package teardown

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestWorkflowIsManualProtectedAndSerializedWithDeployment(t *testing.T) {
	type workflow struct {
		On          map[string]any `yaml:"on"`
		Concurrency struct {
			Group            string `yaml:"group"`
			CancelInProgress bool   `yaml:"cancel-in-progress"`
		} `yaml:"concurrency"`
		Jobs map[string]struct {
			Environment string `yaml:"environment"`
			If          string `yaml:"if"`
		} `yaml:"jobs"`
	}
	load := func(path string) workflow {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var result workflow
		if err := yaml.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	deploy := load("../../.github/workflows/deploy.yaml")
	teardown := load("../../.github/workflows/cluster-teardown.yaml")
	create := load("../../.github/workflows/cluster-create.yaml")
	if len(teardown.On) != 1 || teardown.On["workflow_dispatch"] == nil {
		t.Fatal("cluster teardown must only be manually dispatched")
	}
	dispatch, ok := teardown.On["workflow_dispatch"].(map[string]any)
	if !ok {
		t.Fatal("cluster teardown dispatch is invalid")
	}
	inputs, ok := dispatch["inputs"].(map[string]any)
	if !ok || len(inputs) != 1 || inputs["confirmation"] == nil {
		t.Fatal("cluster teardown must require only one confirmation")
	}
	if teardown.Concurrency.Group == "" || teardown.Concurrency.Group != deploy.Concurrency.Group ||
		teardown.Concurrency.CancelInProgress {
		t.Fatal("cluster teardown must serialize with deployment without cancellation")
	}
	job := teardown.Jobs["teardown"]
	if job.Environment != "lab" || job.If != "github.ref == 'refs/heads/main'" ||
		deploy.Jobs["deploy"].Environment != "lab" {
		t.Fatal("cluster teardown must use the protected environment and main branch")
	}
	if _, ok := create.On["workflow_dispatch"]; !ok || len(create.On) != 1 ||
		create.Concurrency.Group != deploy.Concurrency.Group || create.Concurrency.CancelInProgress ||
		create.Jobs["create"].Environment != "lab" || create.Jobs["create"].If != "github.ref == 'refs/heads/main'" {
		t.Fatal("cluster creation must be manual, protected and serialized with deployment")
	}
}
