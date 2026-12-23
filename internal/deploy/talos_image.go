package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Jasstkn/talos-az-lab/internal/foundation"
)

var talosImageVersion = regexp.MustCompile(`^v1\.15\.[0-9]+$`)
var talosImageStorageAccount = regexp.MustCompile(`^talosimg[a-f0-9]{12}$`)

func checkTalosImageRedirect(request *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many Talos image redirects")
	}
	if request.URL.Scheme != "https" || request.URL.User != nil ||
		(request.URL.Host != "factory.talos.dev" && request.URL.Host != "assets.factory.talos.dev") {
		return errors.New("Talos image redirect left the trusted HTTPS image factory")
	}
	return nil
}

func talosImageDownloadError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return fmt.Errorf("download pinned Talos Azure image: %w", err)
}

func StageTalosImage(ctx context.Context, accountName, version string, bootstrapClient bool) (string, error) {
	if !talosImageStorageAccount.MatchString(accountName) || !talosImageVersion.MatchString(version) {
		return "", errors.New("invalid Talos image storage account or pinned version")
	}
	if bootstrapClient {
		if version != "v1.15.0" {
			return "", errors.New("Azure bootstrap requires the pinned Talos client version")
		}
		if err := stageTalosClient(ctx, accountName); err != nil {
			return "", err
		}
	}
	blobName := foundation.TalosImageBlobName(version)
	url := fmt.Sprintf("https://%s.blob.core.windows.net/talos-images/%s", accountName, blobName)
	exists, err := exec.CommandContext(ctx, "az", "storage", "blob", "exists",
		"--account-name", accountName, "--container-name", "talos-images", "--name", blobName,
		"--auth-mode", "login", "--query", "exists", "--output", "tsv").Output()
	if err != nil {
		return "", fmt.Errorf("check staged Talos image: %w", err)
	}
	switch strings.TrimSpace(string(exists)) {
	case "true":
		return url, nil
	case "false":
	default:
		return "", errors.New("Azure CLI returned an invalid Talos image existence result")
	}
	imageFile, err := downloadTalosImage(ctx, version)
	if err != nil {
		return "", err
	}
	defer os.Remove(imageFile)
	upload := exec.CommandContext(ctx, "az", "storage", "blob", "upload",
		"--account-name", accountName, "--container-name", "talos-images", "--name", blobName,
		"--file", imageFile, "--type", "page", "--auth-mode", "login", "--overwrite",
		"--only-show-errors", "--no-progress", "--output", "none")
	if err := upload.Run(); err != nil {
		return "", fmt.Errorf("upload Talos VHD as an Azure page blob: %w", err)
	}
	return url, nil
}

func stageTalosClient(ctx context.Context, accountName string) error {
	client := &http.Client{Timeout: 5 * time.Minute, CheckRedirect: checkTalosClientRedirect}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://github.com/siderolabs/talos/releases/download/v1.15.0/talosctl-linux-amd64", nil)
	if err != nil {
		return fmt.Errorf("prepare Talos client download: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("download Talos client: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download Talos client: unexpected HTTP status %d", response.StatusCode)
	}
	file, err := os.CreateTemp("", "talosctl-*")
	if err != nil {
		return fmt.Errorf("create temporary Talos client: %w", err)
	}
	defer os.Remove(file.Name())
	copyErr := copyVerifiedTalosClient(file, response.Body, foundation.Talosctl1150SHA256, 200<<20)
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		return fmt.Errorf("download Talos client: %w", errors.Join(copyErr, closeErr))
	}
	upload := exec.CommandContext(ctx, "az", "storage", "blob", "upload",
		"--account-name", accountName, "--container-name", "talos-images", "--name", foundation.Talosctl1150Blob,
		"--file", file.Name(), "--type", "block", "--auth-mode", "login", "--overwrite",
		"--only-show-errors", "--no-progress", "--output", "none")
	if err := upload.Run(); err != nil {
		return fmt.Errorf("upload verified Talos client: %w", err)
	}
	return nil
}

func checkTalosClientRedirect(request *http.Request, via []*http.Request) error {
	if len(via) >= 10 || request.URL.Scheme != "https" || request.URL.User != nil ||
		(request.URL.Host != "github.com" && request.URL.Host != "release-assets.githubusercontent.com") {
		return errors.New("Talos client redirect left trusted HTTPS release hosts")
	}
	return nil
}

func copyVerifiedTalosClient(dst io.Writer, src io.Reader, expectedSHA256 string, maxSize int64) error {
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, hash), io.LimitReader(src, maxSize+1))
	if err != nil {
		return err
	}
	if n > maxSize || hex.EncodeToString(hash.Sum(nil)) != expectedSHA256 {
		return errors.New("downloaded Talos client has invalid size or checksum")
	}
	return nil
}

func downloadTalosImage(ctx context.Context, version string) (string, error) {
	const schematic = "376567988ad370138ad8b2698212367b8edcb69b5fd68c80be1f2ec7d603b4ba"
	url := fmt.Sprintf("https://factory.talos.dev/image/%s/%s/azure-amd64.vhd", schematic, version)
	client := &http.Client{
		Timeout:       10 * time.Minute,
		CheckRedirect: checkTalosImageRedirect,
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("prepare pinned Talos image download: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		return "", talosImageDownloadError(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download pinned Talos Azure image: unexpected HTTP status %d", response.StatusCode)
	}
	if response.ContentLength <= 0 || response.ContentLength > 20<<30 {
		return "", errors.New("Talos Azure image has an invalid or excessive content length")
	}
	file, err := os.CreateTemp("", "talos-azure-*.vhd")
	if err != nil {
		return "", fmt.Errorf("create temporary Talos image: %w", err)
	}
	path := file.Name()
	if err := file.Chmod(0600); err != nil {
		file.Close()
		os.Remove(path)
		return "", fmt.Errorf("protect temporary Talos image: %w", err)
	}
	written, copyErr := io.CopyN(file, response.Body, response.ContentLength)
	closeErr := file.Close()
	if copyErr != nil || written != response.ContentLength {
		os.Remove(path)
		if copyErr != nil {
			return "", fmt.Errorf("download pinned Talos Azure image: %w", errors.Join(copyErr, closeErr))
		}
		return "", errors.New("downloaded Talos Azure image is shorter than its declared length")
	}
	if closeErr != nil {
		os.Remove(path)
		return "", fmt.Errorf("close temporary Talos image: %w", closeErr)
	}
	return filepath.Clean(path), nil
}
