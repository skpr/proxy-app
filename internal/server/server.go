// Package server for handling requests.
package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/skpr/proxy-app/internal/config"
)

// RunParams is passed to the Run() function.
type RunParams struct {
	// Address which the server will respond to requests.
	Addr string
	// Endpoint which this server will proxy to.
	Endpoint string
	// Username which will be used to authenticate with the proxy endpoint with basic authentication.
	Username string
	// Password which will be used to authenticate with the proxy endpoint with basic authentication.
	Password string
	// TrimPathPrefix from backend requests.
	TrimPathPrefix string
}

// Validate the server parameters.
func (p RunParams) Validate() error {
	if p.Addr == "" {
		return fmt.Errorf("not provided: addr")
	}

	if p.Endpoint == "" {
		return fmt.Errorf("not provided: endpoint")
	}

	return nil
}

// Run the server.
func Run(params RunParams, config config.File) error {
	if err := params.Validate(); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}

	endpoint, err := url.Parse(params.Endpoint)
	if err != nil {
		return fmt.Errorf("failed to parse endpoint: %w", err)
	}

	// Don't recompute this for every request...
	basicAuthHeader := ""
	if params.Username != "" {
		basicAuthHeader = fmt.Sprintf("Basic %s", basicAuth(params.Username, params.Password))
	}

	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(endpoint)
			r.SetXForwarded()

			if basicAuthHeader != "" {
				r.Out.Header.Set("Authorization", basicAuthHeader)
			}

			if params.TrimPathPrefix != "" {
				r.Out.URL.Path = strings.TrimPrefix(r.Out.URL.Path, params.TrimPathPrefix)
			}

			// TEMPORARY: Strip "unit" from "_geo_distance" in the "source" param to work around an Elasticsearch bug.
			r.Out.URL.RawQuery = stripGeoDistanceUnit(r.Out.URL.RawQuery)
			// TEMPORARY: Same as above, but for POST requests which carry the query in the body.
			stripGeoDistanceUnitBody(r.Out)
		},
		ModifyResponse: func(r *http.Response) error {
			for headerKey, headerValue := range config.ResponseHeaders {
				r.Header.Set(headerKey, headerValue)
			}

			return nil
		},
	}

	// Debug messaging - also add target to LB.
	fmt.Printf("Starting proxy on addr: %s for endpoint: %s\n", params.Addr, endpoint)

	http.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, err = w.Write([]byte("Ready!"))
	})
	if err != nil {
		return fmt.Errorf("error writing response: %w", err)
	}

	http.Handle("/", proxy)

	return http.ListenAndServe(params.Addr, nil)
}

// Helper function to generate basic auth value.
func basicAuth(username, password string) string {
	auth := username + ":" + password
	return base64.StdEncoding.EncodeToString([]byte(auth))
}
