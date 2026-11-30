// Package release reads GitHub releases and replaces a binary with the one
// of a release. It owns the checks between download and swap: size limits,
// checksums and extraction. It never touches the server process: callers
// stop and start the server around Swap.
package release

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/TheSlopMachine/lifecycle/packaging"
)

// Limits of downloads and archive entries.
const (
	MaxArchiveBytes  int64 = 256 << 20
	MaxChecksumBytes int64 = 1 << 20
	MaxBinaryBytes   int64 = 512 << 20
)

const (
	// DefaultAPIBase is the GitHub REST API root.
	DefaultAPIBase    = "https://api.github.com"
	requestTimeout    = 60 * time.Second
	downloadTimeout   = 10 * time.Minute
	stagingTag        = "update"
	previousTag       = "prev"
	executableFileBit = 0o755
)

// ErrNoRelease reports a repository without a published release.
var ErrNoRelease = errors.New("no release published")

// Release is the latest published release.
type Release struct {
	Tag    string
	Assets map[string]string
}

// Client talks to the GitHub API.
type Client struct {
	// Repository is "owner/name".
	Repository string
	// UserAgent names the program in requests.
	UserAgent  string
	HTTPClient *http.Client
	// APIBase is the API root. Empty means DefaultAPIBase.
	APIBase string
}

// Latest fetches the newest non-draft, non-prerelease release.
func (client Client) Latest(ctx context.Context) (Release, error) {
	base := client.APIBase
	if base == "" {
		base = DefaultAPIBase
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/repos/"+client.Repository+"/releases/latest", nil)
	if err != nil {
		return Release{}, fmt.Errorf("build release request: %w", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", client.userAgent())
	response, err := client.httpClient().Do(request)
	if err != nil {
		return Release{}, fmt.Errorf("query latest release: %w", err)
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return Release{}, ErrNoRelease
	case http.StatusForbidden, http.StatusTooManyRequests:
		return Release{}, rateLimitError(response)
	default:
		return Release{}, fmt.Errorf("query latest release: status %d", response.StatusCode)
	}
	var payload struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&payload); err != nil {
		return Release{}, fmt.Errorf("decode latest release: %w", err)
	}
	if strings.TrimSpace(payload.Tag) == "" {
		return Release{}, errors.New("latest release has no tag")
	}
	release := Release{Tag: payload.Tag, Assets: make(map[string]string, len(payload.Assets))}
	for _, asset := range payload.Assets {
		release.Assets[asset.Name] = asset.URL
	}
	return release, nil
}

// Download fetches url into memory and fails above limit bytes.
func (client Client) Download(ctx context.Context, url string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build download request: %w", err)
	}
	request.Header.Set("User-Agent", client.userAgent())
	response, err := client.httpClient().Do(request)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: status %d", url, response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("download %s: larger than %d bytes", url, limit)
	}
	return data, nil
}

func (client Client) httpClient() *http.Client {
	if client.HTTPClient != nil {
		return client.HTTPClient
	}
	return http.DefaultClient
}

func (client Client) userAgent() string {
	if client.UserAgent != "" {
		return client.UserAgent
	}
	return "lifecycle-updater"
}

func rateLimitError(response *http.Response) error {
	if reset := response.Header.Get("X-RateLimit-Reset"); reset != "" {
		if seconds, err := strconv.ParseInt(reset, 10, 64); err == nil {
			return fmt.Errorf("GitHub API rate limit reached, retry after %s", time.Unix(seconds, 0).Format(time.TimeOnly))
		}
	}
	return fmt.Errorf("GitHub API denied the request: status %d", response.StatusCode)
}

// VerifyChecksum checks data against the entry for assetName in a
// checksums.txt body ("<sha256>  <dir>/<name>" per line).
func VerifyChecksum(checksums []byte, assetName string, data []byte) error {
	sum := sha256.Sum256(data)
	actual := hex.EncodeToString(sum[:])
	for _, line := range strings.Split(string(checksums), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := path.Base(strings.TrimPrefix(fields[len(fields)-1], "*"))
		if name != assetName {
			continue
		}
		if !strings.EqualFold(fields[0], actual) {
			return fmt.Errorf("checksum mismatch for %s", assetName)
		}
		return nil
	}
	return fmt.Errorf("%s has no entry for %s", packaging.ChecksumsAssetName, assetName)
}

// ExtractBinary returns the named executable from a release archive.
func ExtractBinary(archive []byte, binaryName string) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("open archive: %w", err)
	}
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() || path.Base(entry.Name) != binaryName {
			continue
		}
		if entry.UncompressedSize64 > uint64(MaxBinaryBytes) {
			return nil, fmt.Errorf("archive entry %s is larger than %d bytes", entry.Name, MaxBinaryBytes)
		}
		opened, err := entry.Open()
		if err != nil {
			return nil, fmt.Errorf("open archive entry %s: %w", entry.Name, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(opened, MaxBinaryBytes+1))
		closeErr := opened.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read archive entry %s: %w", entry.Name, readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close archive entry %s: %w", entry.Name, closeErr)
		}
		if int64(len(data)) > MaxBinaryBytes {
			return nil, fmt.Errorf("archive entry %s is larger than %d bytes", entry.Name, MaxBinaryBytes)
		}
		return data, nil
	}
	return nil, fmt.Errorf("archive has no %s", binaryName)
}

// Stage writes the new binary next to executable and returns its path.
// Callers run it once to confirm it works before Swap.
func Stage(executable string, binary []byte) (string, error) {
	staging := Sibling(executable, stagingTag)
	if err := os.WriteFile(staging, binary, executableFileBit); err != nil {
		return "", fmt.Errorf("write %s: %w", staging, err)
	}
	if err := os.Chmod(staging, executableFileBit); err != nil {
		_ = os.Remove(staging)
		return "", fmt.Errorf("chmod %s: %w", staging, err)
	}
	return staging, nil
}

// Swap replaces executable with the staged binary and keeps the old one as
// the previous version. Renaming a running executable is allowed on every
// supported OS, so the running process keeps its old code until restart.
// A missing executable is no error: the staged binary takes its place.
func Swap(executable, staging string) (string, error) {
	previous := Sibling(executable, previousTag)
	if err := os.Remove(previous); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("remove %s: %w", previous, err)
	}
	if err := os.Rename(executable, previous); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("move %s aside: %w", executable, err)
		}
		previous = ""
	}
	if err := os.Rename(staging, executable); err != nil {
		if previous == "" {
			return "", fmt.Errorf("install %s: %w", executable, err)
		}
		if restoreErr := os.Rename(previous, executable); restoreErr != nil {
			return "", fmt.Errorf("install %s: %w (restoring the old binary failed: %v)", executable, err, restoreErr)
		}
		return "", fmt.Errorf("install %s: %w", executable, err)
	}
	return previous, nil
}

// Discard removes a staged binary.
func Discard(staging string) error {
	if err := os.Remove(staging); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", staging, err)
	}
	return nil
}

// Sibling names a file next to executable, keeping the extension so
// Windows still treats it as an executable: "app.exe" with tag "update"
// is "app.update.exe".
func Sibling(executable, tag string) string {
	extension := filepath.Ext(executable)
	return strings.TrimSuffix(executable, extension) + "." + tag + extension
}
