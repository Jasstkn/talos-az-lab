package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

type commandRunner func(ctx context.Context, dir string, env []string, out io.Writer, name string, args ...string) error

func runCommand(ctx context.Context, dir string, env []string, out io.Writer, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = out
	cmd.Stderr = os.Stderr
	if name == "talosctl" {
		cmd.Stdin = os.Stdin
	}
	return cmd.Run()
}

func saveTalosConfig(path string, data []byte) (bool, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		info, statErr := os.Lstat(path)
		if statErr != nil {
			return false, fmt.Errorf("inspect existing Talos configuration: %w", statErr)
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return false, errors.New("existing Talos configuration must be a private regular file")
		}
		existing, readErr := os.ReadFile(path)
		if readErr != nil {
			return false, fmt.Errorf("read existing Talos configuration: %w", readErr)
		}
		if !bytes.Equal(existing, data) {
			return false, errors.New("existing Talos configuration differs; choose a new TALOS_CONFIG_PATH")
		}
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("create Talos configuration: %w", err)
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		err = errors.Join(writeErr, closeErr)
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("remove incomplete Talos configuration: %w", removeErr))
		}
		return false, fmt.Errorf("write Talos configuration: %w", err)
	}
	return true, nil
}

func retrieve(ctx context.Context, root, account, talosPath, kubePath string, run commandRunner, output io.Writer) error {
	if talosPath == "" {
		return errors.New("TALOS_CONFIG_PATH must not be empty")
	}
	talosPath, err := filepath.Abs(talosPath)
	if err != nil {
		return fmt.Errorf("resolve Talos configuration path: %w", err)
	}
	if kubePath != "" {
		if kubePath == "-" {
			return errors.New("KUBECONFIG_PATH must be a file, not standard output")
		}
		absoluteKubePath, err := filepath.Abs(kubePath)
		if err != nil {
			return fmt.Errorf("resolve kubeconfig path: %w", err)
		}
		if absoluteKubePath == talosPath {
			return errors.New("Talos configuration and kubeconfig must use different paths")
		}
		kubePath = absoluteKubePath
		if _, err := os.Lstat(kubePath); err == nil {
			return errors.New("KUBECONFIG_PATH already exists; choose a new file")
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("check kubeconfig path: %w", err)
		}
	}
	if account == "" {
		var value bytes.Buffer
		if err := run(ctx, root, nil, &value, "gh", "variable", "get", "AZURE_STORAGE_ACCOUNT", "--env", "lab"); err != nil {
			return fmt.Errorf("look up Azure storage account: %w", err)
		}
		account = strings.TrimSpace(value.String())
	}
	if !regexp.MustCompile(`^[a-z0-9]{3,24}$`).MatchString(account) {
		return errors.New("invalid Azure storage account name")
	}
	if err := os.MkdirAll(filepath.Dir(talosPath), 0700); err != nil {
		return fmt.Errorf("create Talos configuration directory: %w", err)
	}
	env := []string{"AZURE_STORAGE_ACCOUNT=" + account}
	dir := filepath.Join(root, "infra", "talos")
	err = run(ctx, dir, env, io.Discard, "pulumi", "login", "azblob://talos", "--non-interactive")
	var config bytes.Buffer
	if err == nil {
		err = run(ctx, dir, env, &config, "pulumi", "stack", "output", "talosconfig", "--show-secrets", "--stack", "dev", "--non-interactive")
	}
	if err != nil {
		return fmt.Errorf("retrieve Talos configuration: %w", err)
	}
	if config.Len() == 0 {
		return errors.New("Pulumi returned an empty Talos configuration")
	}
	created, err := saveTalosConfig(talosPath, config.Bytes())
	if err != nil {
		return err
	}
	if created {
		fmt.Fprintf(output, "Talos configuration saved to %s\n", talosPath)
	} else {
		fmt.Fprintf(output, "Using existing Talos configuration at %s\n", talosPath)
	}

	args := []string{"kubeconfig"}
	if kubePath != "" {
		args = append(args, "--merge=false", kubePath)
	}
	if err := run(ctx, root, []string{"TALOSCONFIG=" + talosPath}, output, "talosctl", args...); err != nil {
		return fmt.Errorf("retrieve kubeconfig: %w", err)
	}
	return nil
}

func main() {
	root, err := os.Getwd()
	if err == nil {
		err = retrieve(context.Background(), root, os.Getenv("AZURE_STORAGE_ACCOUNT"),
			os.Getenv("TALOS_CONFIG_PATH"), os.Getenv("KUBECONFIG_PATH"), runCommand, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
