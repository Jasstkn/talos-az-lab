package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

type call struct {
	dir  string
	env  []string
	name string
	args []string
}

func TestRetrieve(t *testing.T) {
	for _, tt := range []struct {
		name      string
		account   string
		kubePath  bool
		expectGH  bool
		talosArgs []string
	}{
		{name: "default kubeconfig", expectGH: true, talosArgs: []string{"kubeconfig"}},
		{name: "separate kubeconfig", account: "existingaccount", kubePath: true, talosArgs: []string{"kubeconfig", "--merge=false", "separate"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			talosPath := filepath.Join(root, "private", "talosconfig")
			kubePath := ""
			if tt.kubePath {
				kubePath = filepath.Join(root, "separate")
				tt.talosArgs[2] = kubePath
			}
			var calls []call
			runner := func(_ context.Context, dir string, env []string, out io.Writer, name string, args ...string) error {
				calls = append(calls, call{dir, env, name, args})
				if name == "gh" {
					_, _ = io.WriteString(out, "stateaccount\n")
				}
				if name == "pulumi" && len(args) > 1 && args[1] == "output" {
					_, _ = io.WriteString(out, "private-client-config")
				}
				return nil
			}
			var output bytes.Buffer
			if err := retrieve(context.Background(), root, tt.account, talosPath, kubePath, runner, &output); err != nil {
				t.Fatal(err)
			}
			content, err := os.ReadFile(talosPath)
			if err != nil || string(content) != "private-client-config" {
				t.Fatalf("configuration not saved correctly: %v", err)
			}
			info, err := os.Stat(talosPath)
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("configuration permissions are not private: %v", err)
			}
			if strings.Contains(output.String(), string(content)) {
				t.Fatal("configuration must not appear in output")
			}
			index := 0
			if tt.expectGH {
				if calls[0].name != "gh" {
					t.Fatal("expected GitHub storage account lookup")
				}
				index++
			}
			account := tt.account
			if account == "" {
				account = "stateaccount"
			}
			for _, c := range calls[index : index+2] {
				if c.name != "pulumi" || c.dir != filepath.Join(root, "infra", "talos") ||
					!reflect.DeepEqual(c.env, []string{"AZURE_STORAGE_ACCOUNT=" + account}) {
					t.Fatalf("unexpected Pulumi invocation: %+v", c)
				}
			}
			last := calls[len(calls)-1]
			if last.name != "talosctl" || !reflect.DeepEqual(last.args, tt.talosArgs) ||
				!reflect.DeepEqual(last.env, []string{"TALOSCONFIG=" + talosPath}) {
				t.Fatalf("unexpected talosctl invocation: %+v", last)
			}
		})
	}
}

func TestRetrieveDoesNotOverwrite(t *testing.T) {
	root := t.TempDir()
	talosPath := filepath.Join(root, "talosconfig")
	kubePath := filepath.Join(root, "kubeconfig")
	run := func(_ context.Context, _ string, _ []string, out io.Writer, name string, args ...string) error {
		if name == "pulumi" && len(args) > 1 && args[1] == "output" {
			_, _ = io.WriteString(out, "different")
		}
		if name == "talosctl" {
			t.Fatal("talosctl must not run when a destination conflicts")
		}
		return nil
	}
	if err := os.WriteFile(kubePath, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := retrieve(context.Background(), root, "account", talosPath, kubePath, run, io.Discard); err == nil {
		t.Fatal("expected existing kubeconfig to be rejected")
	}
	if err := os.WriteFile(talosPath, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := retrieve(context.Background(), root, "account", talosPath, "", run, io.Discard); err == nil {
		t.Fatal("expected existing Talos configuration to be rejected")
	}
	for _, path := range []string{talosPath, kubePath} {
		content, err := os.ReadFile(path)
		if err != nil || string(content) != "existing" {
			t.Fatalf("existing configuration changed: %v", err)
		}
	}
}

func TestRetrieveReusesMatchingTalosConfig(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "talosconfig")
	if err := os.WriteFile(path, []byte("private-client-config"), 0600); err != nil {
		t.Fatal(err)
	}
	called := false
	runner := func(_ context.Context, _ string, _ []string, out io.Writer, name string, args ...string) error {
		if name == "pulumi" && len(args) > 1 && args[1] == "output" {
			_, _ = io.WriteString(out, "private-client-config")
		}
		if name == "talosctl" {
			called = true
		}
		return nil
	}
	if err := retrieve(context.Background(), root, "account", path, "", runner, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("expected kubeconfig retrieval to proceed")
	}
}

func TestRetrieveCleansUpIncompleteConfig(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(map[bool]string{false: "command failure", true: "empty output"}[empty], func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "talosconfig")
			runner := func(_ context.Context, _ string, _ []string, out io.Writer, name string, args ...string) error {
				if name == "pulumi" && len(args) > 1 && args[1] == "output" && !empty {
					_, _ = io.WriteString(out, "partial secret")
					return errors.New("failed")
				}
				return nil
			}
			if err := retrieve(context.Background(), root, "account", path, "", runner, io.Discard); err == nil {
				t.Fatal("expected retrieval to fail")
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("incomplete configuration remains: %v", err)
			}
		})
	}
}

func TestRetrieveKeepsTalosConfigIfKubeconfigFails(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "talosconfig")
	runner := func(_ context.Context, _ string, _ []string, out io.Writer, name string, args ...string) error {
		if name == "pulumi" && len(args) > 1 && args[1] == "output" {
			_, _ = io.WriteString(out, "private-client-config")
		}
		if name == "talosctl" {
			return errors.New("connection failed")
		}
		return nil
	}
	if err := retrieve(context.Background(), root, "account", path, "", runner, io.Discard); err == nil {
		t.Fatal("expected kubeconfig retrieval to fail")
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != "private-client-config" {
		t.Fatalf("completed Talos configuration was not retained: %v", err)
	}
}

func TestRetrieveRejectsIdenticalDestinations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	runner := func(context.Context, string, []string, io.Writer, string, ...string) error {
		t.Fatal("commands must not run for identical destinations")
		return nil
	}
	if err := retrieve(context.Background(), ".", "account", path, path, runner, io.Discard); err == nil {
		t.Fatal("expected identical destinations to be rejected")
	}
}

func TestRetrieveRejectsKubeconfigStdout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "talosconfig")
	runner := func(context.Context, string, []string, io.Writer, string, ...string) error {
		t.Fatal("commands must not run when kubeconfig targets stdout")
		return nil
	}
	if err := retrieve(context.Background(), ".", "account", path, "-", runner, io.Discard); err == nil {
		t.Fatal("expected kubeconfig stdout to be rejected")
	}
}

func TestMakeClusterAccess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test helpers use POSIX shell")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{
		"gh":       "#!/bin/sh\nprintf '%s\\n' stateaccount\n",
		"pulumi":   "#!/bin/sh\n[ \"$AZURE_STORAGE_ACCOUNT\" = stateaccount ] || exit 1\nif [ \"$1\" = stack ]; then printf '%s' test-client-config; fi\n",
		"talosctl": "#!/bin/sh\n[ \"$(cat \"$TALOSCONFIG\")\" = test-client-config ] || exit 1\n[ \"$1\" = kubeconfig ] && [ \"$2\" = --merge=false ] || exit 1\nread -r answer || exit 1\n[ \"$answer\" = r ] || exit 1\nprintf '%s' test-kubeconfig > \"$3\"\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	talosPath := filepath.Join(dir, "path with spaces", "talosconfig")
	kubePath := filepath.Join(dir, "kubeconfig with spaces")
	cmd := exec.Command("make", "cluster-access", "TALOS_CONFIG_PATH="+talosPath, "KUBECONFIG_PATH="+kubePath)
	cmd.Dir = root
	cmd.Stdin = strings.NewReader("r\n")
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "AZURE_STORAGE_ACCOUNT=")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make failed: %v\n%s", err, output)
	}
	if strings.Contains(string(output), "test-client-config") {
		t.Fatal("make output exposed Talos configuration")
	}
	for path, want := range map[string]string{talosPath: "test-client-config", kubePath: "test-kubeconfig"} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("unexpected output file: %v", err)
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("output file is not private: %v", err)
		}
	}
}
