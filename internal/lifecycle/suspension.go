package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
)

const marker = "lifecycle/dev/cluster-teardown-suspended"

var accountPattern = regexp.MustCompile(`^[a-z0-9]{3,24}$`)

type AzureCommand func(context.Context, ...string) ([]byte, error)

func AzureCLI(ctx context.Context, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, "az", args...).Output()
}

func exists(ctx context.Context, run AzureCommand, args ...string) (bool, error) {
	args = append(args, "--auth-mode", "login", "--output", "json", "--only-show-errors")
	output, err := run(ctx, args...)
	if err != nil {
		return false, fmt.Errorf("check lifecycle storage: %w", err)
	}
	var result struct {
		Exists *bool `json:"exists"`
	}
	if err := json.Unmarshal(output, &result); err != nil || result.Exists == nil {
		return false, errors.New("lifecycle storage returned an invalid existence result")
	}
	return *result.Exists, nil
}

func Suspended(ctx context.Context, account string, run AzureCommand) (bool, error) {
	if !accountPattern.MatchString(account) || run == nil {
		return false, errors.New("a valid lifecycle storage account and Azure client are required")
	}
	container, err := exists(ctx, run, "storage", "container", "exists",
		"--account-name", account, "--name", "talos")
	if err != nil {
		return false, err
	}
	if !container {
		return false, errors.New("Talos state container is missing; cannot verify lifecycle suspension")
	}
	return exists(ctx, run, "storage", "blob", "exists", "--account-name", account,
		"--container-name", "talos", "--name", marker)
}

func Suspend(ctx context.Context, account string, run AzureCommand) error {
	suspended, err := Suspended(ctx, account, run)
	if err != nil {
		return err
	}
	if suspended {
		return errors.New("deployment is already suspended; inspect the previous teardown before proceeding")
	}
	file, err := os.CreateTemp("", "talos-cluster-suspension-*")
	if err != nil {
		return fmt.Errorf("create lifecycle marker: %w", err)
	}
	defer os.Remove(file.Name())
	if _, err := file.WriteString("cluster teardown suspended deployment\n"); err != nil {
		file.Close()
		return fmt.Errorf("write lifecycle marker: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close lifecycle marker: %w", err)
	}
	if _, err := run(ctx, "storage", "blob", "upload", "--auth-mode", "login",
		"--account-name", account, "--container-name", "talos", "--name", marker,
		"--file", file.Name(), "--if-none-match", "*", "--output", "none", "--only-show-errors"); err != nil {
		return fmt.Errorf("create lifecycle suspension; inspect storage before retrying: %w", err)
	}
	return nil
}

func SuspensionVersion(ctx context.Context, account string, run AzureCommand) (string, error) {
	suspended, err := Suspended(ctx, account, run)
	if err != nil {
		return "", err
	}
	if !suspended {
		return "", errors.New("cluster deployment is not suspended")
	}
	output, err := run(ctx, "storage", "blob", "show", "--auth-mode", "login",
		"--account-name", account, "--container-name", "talos", "--name", marker,
		"--query", "properties.etag", "--output", "json", "--only-show-errors")
	if err != nil {
		return "", fmt.Errorf("read lifecycle marker version: %w", err)
	}
	var etag string
	if err := json.Unmarshal(output, &etag); err != nil || etag == "" {
		return "", errors.New("lifecycle marker has an invalid version")
	}
	return etag, nil
}

func Resume(ctx context.Context, account, etag string, run AzureCommand) error {
	if !accountPattern.MatchString(account) || etag == "" || run == nil {
		return errors.New("a valid lifecycle storage account, marker version and Azure client are required")
	}
	if _, err := run(ctx, "storage", "blob", "delete", "--auth-mode", "login",
		"--account-name", account, "--container-name", "talos", "--name", marker,
		"--if-match", etag, "--output", "none", "--only-show-errors"); err != nil {
		return fmt.Errorf("remove lifecycle suspension: %w", err)
	}
	return nil
}
