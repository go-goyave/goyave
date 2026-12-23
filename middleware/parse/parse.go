package parse

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"goyave.dev/goyave/v6"
	"goyave.dev/goyave/v6/util/fsutil"
)

// Middleware reading the raw request query and body.
//
// First, the query is parsed using Go's standard [url.ParseQuery]. After being flattened
// (single value arrays converted to non-array), the result is put in the [goyave.Request.Query].
// If the parsing fails, returns "400 Bad request".
//
// The body is read only if the "Content-Type" header is set. If
// the body exceeds the configured max upload size (in MiB), "413 Request Entity Too Large"
// is returned.
// If the content type is "application/json", the middleware will attempt
// to unmarshal the body and put the result in the [goyave.Request.Data]. If it fails, returns "400 Bad request".
// If the content-type has another value, Go's standard [http.Request.ParseMultipartForm] is called. The result
// is put inside the [goyave.Request.Data] after being flattened.
// If the form is not a multipart form, attempts [http.Request.ParseForm].
// If [http.Request.ParseMultipartForm] or [http.Request.ParseForm] return
// an error, returns "400 Bad request".
//
// This middleware depletes the request's body reader. You cannot read [goyave.Request.Body] to access the unparsed
// data afterwards.
//
// In `multipart/form-data`, all file parts are automatically converted to [][fsutil.File].
// Inside [goyave.Request.Data], a field of type "file" will therefore always be of type [][fsutil.File].
// It is a slice so it supports multi-file uploads in a single field.
type Middleware struct {
	// MaxUploadSize the maximum size of the request (in MiB).
	MaxUploadSize float64
}

// NewMiddleware returns a new parse middleware.
// The maximum upload size of the request is in MiB.
func NewMiddleware(maxUploadSize float64) *Middleware {
	return &Middleware{
		MaxUploadSize: maxUploadSize,
	}
}

// Handle reads the request query and body and parses it if necessary.
// If the request Data is not nil, the body is not parsed again and the
// middleware immediately passes after parsing the query.
// If the current route is the special "not found" or "method not allowed" route,
// the middleware is skipped and immediately passes.
func (m *Middleware) Handle(next goyave.Handler) goyave.Handler {
	return func(response *goyave.Response, r *goyave.Request) {
		if r.Route.GetName() == goyave.RouteNotFound || r.Route.GetName() == goyave.RouteMethodNotAllowed {
			next(response, r)
			return
		}
		if err := parseQuery(r); err != nil {
			response.Status(http.StatusBadRequest)
			r.Extra[goyave.ExtraParseError{}] = fmt.Errorf("%w: %w", goyave.ErrInvalidQuery, err)
			return
		}

		if r.Data != nil {
			next(response, r)
			return
		}

		r.Data = nil
		contentType := r.Header().Get("Content-Type")
		if contentType != "" {
			// TODO use http.MaxBytesReader? this allows closing the connection automatically after responding
			// Or add an API to request connection closing on Response
			// http.MaxBytesReader(response, r.Body(), maxSize)
			maxSize := int64(m.MaxUploadSize * 1024 * 1024)
			maxValueBytes := maxSize
			var bodyBuf bytes.Buffer
			n, err := io.CopyN(&bodyBuf, r.Body(), maxValueBytes+1)
			if err == nil || err == io.EOF {
				maxValueBytes -= n
				if maxValueBytes < 0 {
					response.Status(http.StatusRequestEntityTooLarge)
					return
				}

				bodyBytes := bodyBuf.Bytes()
				if strings.HasPrefix(contentType, "application/json") {
					var body any
					if err := json.Unmarshal(bodyBytes, &body); err != nil {
						response.Status(http.StatusBadRequest)
						r.Extra[goyave.ExtraParseError{}] = fmt.Errorf("%w: %w", goyave.ErrInvalidJSONBody, err)
					}
					r.Data = body
				} else {
					req := r.Request()
					req.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))
					r.Data, err = generateFlatMap(req, maxSize)
					if err != nil {
						response.Status(http.StatusBadRequest)
						r.Extra[goyave.ExtraParseError{}] = fmt.Errorf("%w: %w", goyave.ErrInvalidContentForType, err)
					}
				}
			} else {
				response.Status(http.StatusBadRequest)
				r.Extra[goyave.ExtraParseError{}] = fmt.Errorf("%w: %w", goyave.ErrErrorInRequestBody, err)
			}
		}

		if response.GetStatus() != http.StatusBadRequest {
			next(response, r)
		}
	}
}

func parseQuery(request *goyave.Request) error {
	if request.Query != nil {
		return nil
	}
	queryParams, err := url.ParseQuery(request.URL().RawQuery)
	if err == nil {
		request.Query = make(map[string]any, len(queryParams))
		flatten(request.Query, queryParams)
	}
	return err
}

func generateFlatMap(request *http.Request, maxSize int64) (map[string]any, error) {
	flatMap := make(map[string]any)
	request.Form = url.Values{} // Prevent Form from being parsed because it would be redundant with our parsing
	err := request.ParseMultipartForm(maxSize)

	if err != nil {
		if err == http.ErrNotMultipart {
			if err := request.ParseForm(); err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}
	}

	if request.PostForm != nil {
		flatten(flatMap, request.PostForm)
	}
	if request.MultipartForm != nil {
		flatten(flatMap, request.MultipartForm.Value)

		for field, headers := range request.MultipartForm.File {
			files, err := fsutil.ParseMultipartFiles(headers)
			if err != nil {
				return nil, err
			}
			flatMap[field] = files
		}
	}

	// Source form is not needed anymore, clear it.
	request.Form = nil
	request.PostForm = nil
	request.MultipartForm = nil

	return flatMap, nil
}

func flatten(dst map[string]any, values url.Values) {
	for field, value := range values {
		if len(value) > 1 {
			dst[field] = value
		} else {
			dst[field] = value[0]
		}
	}
}
