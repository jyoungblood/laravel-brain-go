package feature_test

import (
	contracts "app/tests/feature/testdata/scannercontracts"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestNativeParenthesizedAssignments(t *testing.T) {
	if got := contracts.ParenthesizedFunctionAssignment(); got != "second" {
		t.Fatal(got)
	}
	if got := contracts.ParenthesizedFunctionSwap(); got != "second:first" {
		t.Fatal(got)
	}
	if got := contracts.ParenthesizedStringAssignment(); got != "first:second" {
		t.Fatal(got)
	}
}

type assignmentTransport func(*http.Request) (*http.Response, error)

func (f assignmentTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}
func TestNativeParenthesizedRequestURL(t *testing.T) {
	client := &http.Client{Transport: assignmentTransport(func(request *http.Request) (*http.Response, error) {
		if got := request.URL.String(); got != "https://assignment.test/second" {
			t.Errorf("url=%q", got)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Header: make(http.Header)}, nil
	})}
	if err := contracts.ParenthesizedHTTPRequest(client); err != nil {
		t.Fatal(err)
	}
}
