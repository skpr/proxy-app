package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func decodeSource(t *testing.T, rawQuery string) any {
	t.Helper()

	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		t.Fatalf("failed to parse query: %v", err)
	}

	var body any
	if err := json.Unmarshal([]byte(query.Get("source")), &body); err != nil {
		t.Fatalf("failed to decode source: %v", err)
	}

	return body
}

func TestStripGeoDistanceUnit(t *testing.T) {
	input := `source_content_type=application%2Fjson&source=%7B%22from%22:0,%22size%22:25,%22_source%22:false,%22sort%22:%5B%7B%22_geo_distance%22:%7B%22geolocation%22:%7B%22lat%22:%22-33.9521%22,%22lon%22:%22150.8961%22%7D,%22unit%22:%22km%22,%22distance_type%22:%22arc%22,%22mode%22:%22min%22%7D%7D%5D,%22query%22:%7B%22bool%22:%7B%22filter%22:%5B%7B%22term%22:%7B%22type%22:%22service_provider%22%7D%7D,%7B%22term%22:%7B%22status%22:%22true%22%7D%7D,%7B%22terms%22:%7B%22agency%22:%5B%22401%22%5D%7D%7D,%7B%22terms%22:%7B%22category%22:%5B%229225%22%5D%7D%7D,%7B%22geo_distance%22:%7B%22geolocation%22:%7B%22lat%22:%22-33.9521%22,%22lon%22:%22150.8961%22%7D,%22distance%22:%221000km%22%7D%7D%5D%7D%7D,%22fields%22:%5B%22address_line1%22,%22address_line2%22,%22administrative_area%22,%22category_name%22,%22email_address%22,%22field_enquiry%22,%22field_enquiry_title%22,%22geolocation%22,%22id%22,%22key%22,%22label%22,%22link%22,%22link_title%22,%22locality%22,%22phone_number%22,%22postal_code%22,%22processed%22,%22summary%22,%22working_hours%22%5D%7D`
	expected := `source_content_type=application%2Fjson&source=%7B%22from%22:0,%22size%22:25,%22_source%22:false,%22sort%22:%5B%7B%22_geo_distance%22:%7B%22geolocation%22:%7B%22lat%22:%22-33.9521%22,%22lon%22:%22150.8961%22%7D,%22distance_type%22:%22arc%22,%22mode%22:%22min%22%7D%7D%5D,%22query%22:%7B%22bool%22:%7B%22filter%22:%5B%7B%22term%22:%7B%22type%22:%22service_provider%22%7D%7D,%7B%22term%22:%7B%22status%22:%22true%22%7D%7D,%7B%22terms%22:%7B%22agency%22:%5B%22401%22%5D%7D%7D,%7B%22terms%22:%7B%22category%22:%5B%229225%22%5D%7D%7D,%7B%22geo_distance%22:%7B%22geolocation%22:%7B%22lat%22:%22-33.9521%22,%22lon%22:%22150.8961%22%7D,%22distance%22:%221000km%22%7D%7D%5D%7D%7D,%22fields%22:%5B%22address_line1%22,%22address_line2%22,%22administrative_area%22,%22category_name%22,%22email_address%22,%22field_enquiry%22,%22field_enquiry_title%22,%22geolocation%22,%22id%22,%22key%22,%22label%22,%22link%22,%22link_title%22,%22locality%22,%22phone_number%22,%22postal_code%22,%22processed%22,%22summary%22,%22working_hours%22%5D%7D`

	got := stripGeoDistanceUnit(input)

	if !reflect.DeepEqual(decodeSource(t, got), decodeSource(t, expected)) {
		t.Fatalf("source mismatch\n got: %s\nwant: %s", got, expected)
	}

	gotQuery, _ := url.ParseQuery(got)
	if gotQuery.Get("source_content_type") != "application/json" {
		t.Fatalf("source_content_type was not preserved: %s", got)
	}
}

func TestStripGeoDistanceUnitAnyValue(t *testing.T) {
	for _, unit := range []string{`"km"`, `"m"`, `"mi"`, `123`, `null`} {
		input := url.Values{"source": {`{"sort":[{"_geo_distance":{"loc":{"lat":1,"lon":2},"unit":` + unit + `}}]}`}}.Encode()

		got := decodeSource(t, stripGeoDistanceUnit(input))
		want := decodeSource(t, url.Values{"source": {`{"sort":[{"_geo_distance":{"loc":{"lat":1,"lon":2}}}]}`}}.Encode())

		if !reflect.DeepEqual(got, want) {
			t.Fatalf("unit %s was not stripped: %v", unit, got)
		}
	}
}

func TestStripGeoDistanceUnitUnchanged(t *testing.T) {
	for _, input := range []string{
		"",
		"q=foo",
		"source=not-json",
		// "unit" outside of _geo_distance (e.g. a term filter on a field named unit) is left alone.
		url.Values{"source": {`{"query":{"term":{"unit":"km"}}}`}}.Encode(),
		// "unit" in a different query param is left alone.
		url.Values{"other": {`{"sort":[{"_geo_distance":{"unit":"km"}}]}`}}.Encode(),
	} {
		if got := stripGeoDistanceUnit(input); got != input {
			t.Fatalf("expected query to be unchanged\n got: %s\nwant: %s", got, input)
		}
	}
}

func newPostRequest(t *testing.T, method, body string) *http.Request {
	t.Helper()

	r, err := http.NewRequest(method, "http://example.com/index/_search", strings.NewReader(body))
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}

	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Content-Length", strconv.Itoa(len(body)))

	return r
}

func readBody(t *testing.T, r *http.Request) string {
	t.Helper()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}

	if int64(len(body)) != r.ContentLength {
		t.Fatalf("content length %d does not match body length %d", r.ContentLength, len(body))
	}

	return string(body)
}

func TestStripGeoDistanceUnitBody(t *testing.T) {
	input := `{"from":0,"size":25,"sort":[{"_geo_distance":{"geolocation":{"lat":"-33.9521","lon":"150.8961"},"unit":"km","distance_type":"arc","mode":"min"}}],"query":{"bool":{"filter":[{"geo_distance":{"geolocation":{"lat":"-33.9521","lon":"150.8961"},"distance":"1000km"}}]}}}`
	expected := `{"from":0,"size":25,"sort":[{"_geo_distance":{"geolocation":{"lat":"-33.9521","lon":"150.8961"},"distance_type":"arc","mode":"min"}}],"query":{"bool":{"filter":[{"geo_distance":{"geolocation":{"lat":"-33.9521","lon":"150.8961"},"distance":"1000km"}}]}}}`

	r := newPostRequest(t, http.MethodPost, input)
	stripGeoDistanceUnitBody(r)

	var got, want any
	if err := json.Unmarshal([]byte(readBody(t, r)), &got); err != nil {
		t.Fatalf("failed to decode body: %v", err)
	}

	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		t.Fatalf("failed to decode expected: %v", err)
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("body mismatch\n got: %v\nwant: %v", got, want)
	}

	if r.Header.Get("Content-Length") != "" {
		t.Fatalf("stale Content-Length header was not removed")
	}

	// GetBody must return the rewritten body for retries/redirects.
	replay, err := r.GetBody()
	if err != nil {
		t.Fatalf("GetBody failed: %v", err)
	}

	replayed, _ := io.ReadAll(replay)
	if int64(len(replayed)) != r.ContentLength {
		t.Fatalf("GetBody returned %d bytes, want %d", len(replayed), r.ContentLength)
	}
}

func TestStripGeoDistanceUnitBodyUnchanged(t *testing.T) {
	ndjson := "{\"index\":\"a\"}\n{\"sort\":[{\"_geo_distance\":{\"unit\":\"km\"}}]}\n"

	for _, tc := range []struct {
		name   string
		method string
		body   string
	}{
		{"not json", http.MethodPost, "not-json"},
		{"no geo distance", http.MethodPost, `{"query":{"term":{"unit":"km"}}}`},
		{"no unit", http.MethodPost, `{"sort":[{"_geo_distance":{"loc":{"lat":1,"lon":2}}}]}`},
		{"ndjson", http.MethodPost, ndjson},
		{"put", http.MethodPut, `{"sort":[{"_geo_distance":{"unit":"km"}}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPostRequest(t, tc.method, tc.body)
			stripGeoDistanceUnitBody(r)

			if got := readBody(t, r); got != tc.body {
				t.Fatalf("expected body to be unchanged\n got: %s\nwant: %s", got, tc.body)
			}
		})
	}
}

func TestStripGeoDistanceUnitBodyContentEncoded(t *testing.T) {
	body := `{"sort":[{"_geo_distance":{"unit":"km"}}]}`

	r := newPostRequest(t, http.MethodPost, body)
	r.Header.Set("Content-Encoding", "gzip")
	stripGeoDistanceUnitBody(r)

	if got := readBody(t, r); got != body {
		t.Fatalf("expected body to be unchanged\n got: %s\nwant: %s", got, body)
	}
}
