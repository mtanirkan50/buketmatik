// Package selfupdate brings a receiver to the newest release without a
// shell: it finds the release, downloads the package for this receiver,
// checks it, and has the image's own package manager install it.
//
// What may be installed is fixed: the packages of this project's releases on
// GitHub, over https with the certificates built into the service (the
// receiver's own are usually years old, and the "do not verify certificates"
// setting for playlists does not apply here), and only when they match the
// release's SHA256SUMS. Nothing in a request can name another file.
package selfupdate

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Releases is where new versions are published.
const Releases = "https://github.com/mtanirkan50/buketmatik/releases"

const (
	maxPackage = 64 << 20
	maxSums    = 64 << 10
	agent      = "BuketMatik"
)

// Source is a releases page; the zero value is the project's own.
type Source struct {
	Base   string
	Client *http.Client
}

func (s Source) base() string {
	if s.Base == "" {
		return Releases
	}
	return strings.TrimRight(s.Base, "/")
}

func (s Source) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != "https" {
			return errors.New("the download left https")
		}
		return nil
	}}
}

var versionPattern = regexp.MustCompile(`^\d+(?:\.\d+){1,3}$`)

// Latest is the version of the newest release. The releases page redirects
// to it; unlike GitHub's API that has no limit per address.
func (s Source) Latest(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base()+"/latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", agent)
	c := *s.client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	to, err := resp.Location()
	if err != nil {
		return "", fmt.Errorf("the releases page answered: %s", resp.Status)
	}
	v := strings.TrimPrefix(path.Base(to.Path), "v")
	if !versionPattern.MatchString(v) {
		return "", errors.New("there is no release yet")
	}
	return v, nil
}

// Newer reports whether version a is newer than b. Development builds
// ("dev") are older than every release.
func Newer(a, b string) bool {
	if !versionPattern.MatchString(a) {
		return false
	}
	if !versionPattern.MatchString(b) {
		return true
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(x), len(y)); i++ {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return m > n
		}
	}
	return false
}

// Asset is the package for this receiver: manager is "opkg" or "dpkg",
// debArch what dpkg calls the image's architecture (or "").
func Asset(manager, goarch, debArch string) (string, error) {
	cpu := map[string][2]string{"mipsle": {"mipsel", "mipsel"}, "arm": {"armv7", "armhf"}, "arm64": {"aarch64", "arm64"}}[goarch]
	if cpu[0] == "" {
		return "", fmt.Errorf("there is no package for %s", goarch)
	}
	switch manager {
	case "opkg":
		return "buketmatik_" + cpu[0] + ".ipk", nil
	case "dpkg":
		switch debArch {
		case "mipsel", "armhf", "arm64":
			cpu[1] = debArch
		}
		return "buketmatik_" + cpu[1] + ".deb", nil
	}
	return "", errors.New("the image has neither opkg nor dpkg")
}

// ThisAsset is Asset for the running program.
func ThisAsset(manager, debArch string) (string, error) {
	return Asset(manager, runtime.GOARCH, debArch)
}

func (s Source) open(ctx context.Context, version, name string) (*http.Response, error) {
	if !versionPattern.MatchString(version) {
		return nil, fmt.Errorf("invalid version %q", version)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base()+"/download/v"+version+"/"+name, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", name, resp.Status)
	}
	return resp, nil
}

// checksum reads the asset's line of the release's SHA256SUMS.
func (s Source) checksum(ctx context.Context, version, asset string) (string, error) {
	resp, err := s.open(ctx, version, "SHA256SUMS")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(io.LimitReader(resp.Body, maxSums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			if b, err := hex.DecodeString(f[0]); err == nil && len(b) == sha256.Size {
				return strings.ToLower(f[0]), nil
			}
		}
	}
	return "", fmt.Errorf("SHA256SUMS does not list %s", asset)
}

// Download fetches the asset of a release into dir and checks it.
func (s Source) Download(ctx context.Context, version, asset, dir string, progress func(done, total int64)) (string, error) {
	want, err := s.checksum(ctx, version, asset)
	if err != nil {
		return "", err
	}
	resp, err := s.open(ctx, version, asset)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	file := filepath.Join(dir, asset)
	f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	count := &counter{total: resp.ContentLength, tell: progress}
	n, err := io.Copy(io.MultiWriter(f, sum, count), io.LimitReader(resp.Body, maxPackage+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
	case n > maxPackage:
		err = errors.New("the package is far too large")
	case hex.EncodeToString(sum.Sum(nil)) != want:
		err = errors.New("the download is damaged: its checksum does not match SHA256SUMS")
	default:
		err = isPackage(file)
	}
	if err != nil {
		os.Remove(file)
		return "", err
	}
	return file, nil
}

func isPackage(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	magic := make([]byte, 8)
	if _, err := io.ReadFull(f, magic); err != nil || string(magic) != "!<arch>\n" {
		return errors.New("the download is not a package")
	}
	return nil
}

type counter struct {
	done, total int64
	tell        func(done, total int64)
}

func (c *counter) Write(p []byte) (int, error) {
	c.done += int64(len(p))
	if c.tell != nil {
		c.tell(c.done, c.total)
	}
	return len(p), nil
}
