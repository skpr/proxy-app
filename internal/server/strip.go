package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	// sourceQueryParam is the Elasticsearch query string parameter which carries the request body.
	sourceQueryParam = "source"
	// geoDistanceKey is the Elasticsearch sort key which contains the unit field we strip.
	geoDistanceKey = "_geo_distance"
	// unitKey is the field which is removed from geo distance sorts.
	unitKey = "unit"
)

// stripGeoDistanceUnit removes the "unit" field from any "_geo_distance" object
// found in the JSON encoded "source" query parameter.
//
// TEMPORARY: This works around an Elasticsearch bug triggered by the "unit" field.
// Remove once the upstream issue is resolved.
//
// The raw query is returned unchanged if the "source" param is missing, is not
// valid JSON, or contains no "unit" field to strip.
func stripGeoDistanceUnit(rawQuery string) string {
	if !strings.Contains(rawQuery, sourceQueryParam+"=") {
		return rawQuery
	}

	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return rawQuery
	}

	source := query.Get(sourceQueryParam)
	if source == "" {
		return rawQuery
	}

	stripped, ok := stripGeoDistanceUnitJSON([]byte(source))
	if !ok {
		return rawQuery
	}

	query.Set(sourceQueryParam, string(stripped))

	return query.Encode()
}

// stripGeoDistanceUnitBody removes the "unit" field from any "_geo_distance" object
// found in the JSON request body of a POST request.
//
// TEMPORARY: This works around an Elasticsearch bug triggered by the "unit" field.
// Remove once the upstream issue is resolved.
//
// The body is left unchanged if the request is not a POST, is content encoded,
// is not a single valid JSON document, or contains no "unit" field to strip.
func stripGeoDistanceUnitBody(r *http.Request) {
	if r.Method != http.MethodPost || r.Body == nil || r.Body == http.NoBody {
		return
	}

	// Compressed bodies would need to be decoded first, leave them alone.
	if r.Header.Get("Content-Encoding") != "" {
		return
	}

	original := r.Body

	body, err := io.ReadAll(original)
	if err != nil {
		// Replay what was read, followed by the read error, so the upstream sees the same failure.
		r.Body = readCloser{io.MultiReader(bytes.NewReader(body), errReader{err}), original}
		return
	}

	_ = original.Close()

	if stripped, ok := stripGeoDistanceUnitJSON(body); ok {
		body = stripped
	}

	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	r.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(body)), nil
	}

	// The transport derives Content-Length from r.ContentLength.
	r.Header.Del("Content-Length")
}

// stripGeoDistanceUnitJSON removes "unit" from every "_geo_distance" object in
// a single JSON document. Returns the re-encoded document and true if anything
// was removed, otherwise nil and false.
func stripGeoDistanceUnitJSON(data []byte) ([]byte, bool) {
	// Cheap check to avoid decoding payloads which can't contain a match.
	if !bytes.Contains(data, []byte(geoDistanceKey)) {
		return nil, false
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	// Preserve numbers exactly as provided, rather than converting to float64.
	decoder.UseNumber()

	var body any
	if err := decoder.Decode(&body); err != nil {
		return nil, false
	}

	// Only handle a single JSON document (e.g. not NDJSON payloads such as _msearch or _bulk).
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, false
	}

	if !removeGeoDistanceUnit(body) {
		return nil, false
	}

	var buf bytes.Buffer

	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(body); err != nil {
		return nil, false
	}

	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), true
}

// removeGeoDistanceUnit walks the decoded JSON and deletes "unit" from every
// "_geo_distance" object. Returns true if anything was removed.
func removeGeoDistanceUnit(node any) bool {
	removed := false

	switch v := node.(type) {
	case map[string]any:
		for key, child := range v {
			if key == geoDistanceKey {
				if geo, ok := child.(map[string]any); ok {
					if _, exists := geo[unitKey]; exists {
						delete(geo, unitKey)

						removed = true
					}
				}
			}

			if removeGeoDistanceUnit(child) {
				removed = true
			}
		}
	case []any:
		for _, child := range v {
			if removeGeoDistanceUnit(child) {
				removed = true
			}
		}
	}

	return removed
}

// readCloser pairs a reader with the original body's closer.
type readCloser struct {
	io.Reader
	io.Closer
}

// errReader always returns the wrapped error.
type errReader struct {
	err error
}

func (e errReader) Read([]byte) (int, error) {
	return 0, e.err
}
