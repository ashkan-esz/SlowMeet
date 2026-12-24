package httpserver

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	webassets "SlowMeet/web"
)

func getAsset(t *testing.T, target string, gzip bool) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, target, nil)
	if gzip {
		request.Header.Set("Accept-Encoding", "gzip")
	}
	response := httptest.NewRecorder()
	withSecurityHeaders(newStaticFileHandler("Versions")).ServeHTTP(response, request)
	return response
}

// Every script and stylesheet a page names is requested by content version
// and may be kept for good; the page itself, and any other address of the
// same file, is still checked with the server.
func TestPageAssetsAreVersionedAndImmutable(t *testing.T) {
	const immutable = "public, max-age=31536000, immutable"
	const revalidate = "public, max-age=0, must-revalidate"
	tag := regexp.MustCompile(`(?:src|href)="(/(?:js|css)/[^"]+)"`)
	for _, page := range []string{"/", "/index.html", "/admin.html"} {
		response := getAsset(t, page, false)
		if got := response.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s Cache-Control = %q, want no-cache", page, got)
		}
		addresses := tag.FindAllStringSubmatch(response.Body.String(), -1)
		if len(addresses) < 3 {
			t.Fatalf("%s names %d scripts and stylesheets", page, len(addresses))
		}
		for _, match := range addresses {
			path, _, versioned := strings.Cut(match[1], "?v=")
			if !versioned {
				t.Errorf("%s requests %s without a version", page, path)
				continue
			}
			for _, gzip := range []bool{false, true} {
				asset := getAsset(t, match[1], gzip)
				if asset.Code != http.StatusOK || asset.Header().Get("Cache-Control") != immutable {
					t.Errorf("%s (gzip %v) = %d, Cache-Control %q", match[1], gzip, asset.Code, asset.Header().Get("Cache-Control"))
				}
				for _, other := range []string{path, path + "?v=0123456789abcdef", match[1] + "&x=1"} {
					if got := getAsset(t, other, gzip).Header().Get("Cache-Control"); got != revalidate {
						t.Errorf("%s (gzip %v) Cache-Control = %q, want %q", other, gzip, got, revalidate)
					}
				}
			}
		}
	}
}

func TestLanguageCatalogsAreVersioned(t *testing.T) {
	body := getAsset(t, "/", false).Body.String()
	list := regexp.MustCompile(`data-catalog-versions="([^"]+)"`).FindStringSubmatch(body)
	if list == nil {
		t.Fatal("the page lists no catalog versions")
	}
	entries, err := webassets.Files.ReadDir("js/i18n")
	if err != nil {
		t.Fatal(err)
	}
	versions := strings.Fields(list[1])
	if len(versions) != len(entries) {
		t.Fatalf("%d catalog versions for %d catalogs", len(versions), len(entries))
	}
	for _, item := range versions {
		code, version, _ := strings.Cut(item, "=")
		got := getAsset(t, "/js/i18n/"+code+".js?v="+version, true)
		if got.Code != http.StatusOK || !strings.Contains(got.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("catalog %s = %d, %q", item, got.Code, got.Header().Get("Cache-Control"))
		}
	}
}

// The meeting page's one inline script is allowed by its hash alone, and
// comes before the stylesheet, which would hold it back.
func TestLoadWatchdogIsInlinedAndAllowedByHash(t *testing.T) {
	for _, page := range []string{"/", "/index.html"} {
		response := getAsset(t, page, false)
		body := response.Body.String()
		inline := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindAllStringSubmatchIndex(body, -1)
		if len(inline) != 1 {
			t.Fatalf("%s has %d inline scripts, want 1", page, len(inline))
		}
		script := body[inline[0][2]:inline[0][3]]
		if !strings.Contains(script, "startLoadWatchdog") {
			t.Fatalf("%s: the inline script is not the watchdog", page)
		}
		if inline[0][0] > strings.Index(body, `rel="stylesheet"`) {
			t.Errorf("%s: the watchdog comes after the stylesheet", page)
		}
		sum := sha256.Sum256([]byte(script))
		want := "script-src 'self' 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "';"
		if policy := response.Header().Get("Content-Security-Policy"); !strings.Contains(policy, want) {
			t.Errorf("%s policy %q lacks %q", page, policy, want)
		}
	}
	for _, other := range []string{"/admin.html", "/js/app.js"} {
		if policy := getAsset(t, other, false).Header().Get("Content-Security-Policy"); !strings.Contains(policy, "script-src 'self';") {
			t.Errorf("%s policy %q allows more than its own scripts", other, policy)
		}
	}
}
