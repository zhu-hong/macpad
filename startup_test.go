package main

import (
	"regexp"
	"testing"
)

func TestPageURLsForWildcardListenUseLANAddresses(t *testing.T) {
	got := pageURLs("0.0.0.0", 8080, "abc", []string{"192.168.10.18", "10.0.0.7"})
	want := []string{
		"http://192.168.10.18:8080/?token=abc",
		"http://10.0.0.7:8080/?token=abc",
	}
	if !equalStrings(got, want) {
		t.Fatalf("pageURLs() = %#v, want %#v", got, want)
	}
}

func TestPageURLsForWildcardListenFallBackToLocalhost(t *testing.T) {
	got := pageURLs("0.0.0.0", 8080, "abc", nil)
	want := []string{"http://localhost:8080/?token=abc"}
	if !equalStrings(got, want) {
		t.Fatalf("pageURLs() = %#v, want %#v", got, want)
	}
}

func TestPageURLsForLoopbackListenOnlyExposeLocalhost(t *testing.T) {
	got := pageURLs("127.0.0.1", 9090, "abc", []string{"192.168.10.18"})
	want := []string{"http://127.0.0.1:9090/?token=abc"}
	if !equalStrings(got, want) {
		t.Fatalf("pageURLs() = %#v, want %#v", got, want)
	}
}

func TestPageURLsForSpecificAddress(t *testing.T) {
	got := pageURLs("192.168.10.18", 8080, "abc", nil)
	want := []string{"http://192.168.10.18:8080/?token=abc"}
	if !equalStrings(got, want) {
		t.Fatalf("pageURLs() = %#v, want %#v", got, want)
	}
}

func TestAccessTokenIsURLSafeAndRandom(t *testing.T) {
	first, err := newAccessToken()
	if err != nil {
		t.Fatal(err)
	}
	second, err := newAccessToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 22 {
		t.Fatalf("token length = %d, want 22", len(first))
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(first) {
		t.Fatalf("token %q is not URL-safe", first)
	}
	if first == second {
		t.Fatal("two generated access tokens are identical")
	}
}

func TestTokenInPageURLIsQueryEscaped(t *testing.T) {
	got := pageURLs("127.0.0.1", 8080, "a+b/c=", nil)
	want := []string{"http://127.0.0.1:8080/?token=a%2Bb%2Fc%3D"}
	if !equalStrings(got, want) {
		t.Fatalf("pageURLs() = %#v, want %#v", got, want)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
