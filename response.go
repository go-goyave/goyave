package goyave

import (
	"bufio"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"sync"

	"github.com/samber/lo"
	"goyave.dev/goyave/v6/slogx"
	"goyave.dev/goyave/v6/util/errwrap"
	"goyave.dev/goyave/v6/util/fsutil"
)

var (
	// ErrNotHijackable returned by [Response.Hijack] if the underlying
	// http.ResponseWriter doesn't implement [http.Hijacker]. This can
	// happen with HTTP/2 connections.
	ErrNotHijackable = errors.New("underlying http.ResponseWriter doesn't implement http.Hijacker")
)

// PreWriter is a writter that needs to alter the response headers or status before they are written.
// If implemented, [PreWriter.PreWrite] will be called right before the first [Response.Write] operation.
type PreWriter interface {
	PreWrite(b []byte)
}

// The Flusher interface is implemented by writers that allow
// handlers to flush buffered data to the client.
//
// Note that even for writers that support flushing, if the client
// is connected through an HTTP proxy, the buffered data may not reach
// the client until the response completes.
type Flusher interface {
	Flush() error
}

// CommonWriter is a component meant to be used with composition
// to avoid having to implement the base behavior of the common interfaces
// a chained writer has to implement ([PreWriter.PreWrite], [io.Writer.Write], [io.Closer.Close], [Flusher.Flush])
type CommonWriter struct {
	wr io.Writer
}

// NewCommonWriter create a new common writer that will output to the given [io.Writer].
func NewCommonWriter(wr io.Writer) CommonWriter {
	return CommonWriter{
		wr: wr,
	}
}

// PreWrite calls [PreWriter.PreWrite] on the
// child writer if it implements it.
func (w CommonWriter) PreWrite(b []byte) {
	if pr, ok := w.wr.(PreWriter); ok {
		pr.PreWrite(b)
	}
}

func (w CommonWriter) Write(b []byte) (int, error) {
	n, err := w.wr.Write(b)
	return n, errwrap.New(err)
}

// Close the underlying writer if it implements [io.Closer].
func (w CommonWriter) Close() error {
	if wr, ok := w.wr.(io.Closer); ok {
		return errwrap.New(wr.Close())
	}
	return nil
}

// Flush the underlying writer if it implements [Flusher] or [http.Flusher].
func (w *CommonWriter) Flush() error {
	switch flusher := w.wr.(type) {
	case Flusher:
		return errwrap.New(flusher.Flush())
	case http.Flusher:
		flusher.Flush()
	}
	return nil
}

// Writer returns the underlying writer.
func (w *CommonWriter) Writer() io.Writer {
	return w.wr
}

// Response implementation wrapping [http.ResponseWriter]. Writing an HTTP response without
// using it is incorrect. This acts as a proxy to one or many [io.Writer] chained, with the original
// [http.ResponseWriter] always last.
type Response struct {
	writer         io.Writer
	responseWriter http.ResponseWriter
	server         *Server
	request        *Request
	err            *errwrap.Error
	status         int

	size int64

	// Used to check if controller didn't write anything so
	// core can write default 204 No Content.
	// See RFC 9110, 15.3.5
	empty       bool
	wroteHeader bool
	hijacked    bool
}

var responsePool = sync.Pool{
	New: func() any {
		return &Response{}
	},
}

// NewResponse create a new Response using the given [http.ResponseWriter] and request.
func NewResponse(server *Server, request *Request, writer http.ResponseWriter) *Response {
	resp := responsePool.Get().(*Response)
	resp.reset(server, request, writer)
	return resp
}

func (r *Response) reset(server *Server, request *Request, writer http.ResponseWriter) {
	r.writer = writer
	r.responseWriter = writer
	r.server = server
	r.request = request
	r.err = nil
	r.status = 0
	r.size = 0
	r.empty = true
	r.wroteHeader = false
	r.hijacked = false
}

// --------------------------------------
// PreWriter implementation

// PreWrite writes the response header after calling [PreWriter.PreWrite] on the
// child writer if it implements it.
func (r *Response) PreWrite(b []byte) {
	if r.empty {
		if pr, ok := r.writer.(PreWriter); ok {
			pr.PreWrite(b)
		}
	}
	r.empty = false
	if !r.wroteHeader {
		if r.status == 0 {
			r.status = http.StatusOK
		}
		r.WriteHeader(r.status)
	}
}

// --------------------------------------
// http.ResponseWriter implementation

// Write writes the data as a response.
// See [http.ResponseWriter.Write].
func (r *Response) Write(data []byte) (int, error) {
	r.PreWrite(data)
	n, err := r.writer.Write(data)
	r.size += int64(n)
	return n, errwrap.New(err)
}

// WriteHeader sends an HTTP response header with the provided status code.
// Prefer using [Response.Status] method instead.
// Calling this method a second time will have no effect.
func (r *Response) WriteHeader(status int) {
	if !r.wroteHeader {
		r.status = status
		r.wroteHeader = true
		r.responseWriter.WriteHeader(status)
	}
}

// Header returns the header map that will be sent.
func (r *Response) Header() http.Header {
	return r.responseWriter.Header()
}

// Cookie add a "Set-Cookie" header to the response.
// The provided cookie must have a valid Name. Invalid cookies may be
// silently dropped.
func (r *Response) Cookie(cookie *http.Cookie) {
	http.SetCookie(r.responseWriter, cookie)
}

// Flush sends any buffered data to the client if the underlying
// writer implements [Flusher].
//
// If the response headers have not been written already, [PreWriter.PreWrite] will
// be called with an empty byte slice.
func (r *Response) Flush() {
	if !r.wroteHeader {
		r.PreWrite([]byte{})
	}
	switch flusher := r.writer.(type) {
	case Flusher:
		if err := flusher.Flush(); err != nil {
			r.server.logger.Error(errwrap.New(err))
		}
	case http.Flusher:
		flusher.Flush()
	}
}

// --------------------------------------
// http.Hijacker implementation

// Hijack implements the [http.Hijacker.Hijack] method.
// For more details, check [http.Hijacker].
//
// Returns [ErrNotHijackable] if the underlying [http.ResponseWriter] doesn't
// implement [http.Hijacker]. This can happen with HTTP/2 connections.
//
// Middleware executed after controller handlers, as well as status handlers,
// keep working as usual after a connection has been hijacked.
// Callers should properly set the response status to ensure middleware and
// status handler execute correctly. Usually, callers of the Hijack method
// set the HTTP status to http.StatusSwitchingProtocols.
// If no status is set, the regular behavior will be kept and `204 No Content`
// will be set as the response status.
func (r *Response) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := r.responseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, ErrNotHijackable
	}
	c, b, e := hijacker.Hijack()
	if e == nil {
		r.hijacked = true
	}
	return c, b, errwrap.New(e)
}

// Hijacked returns true if the underlying connection has been successfully hijacked
// via the [Response.Hijack] method.
func (r *Response) Hijacked() bool {
	return r.hijacked
}

// --------------------------------------
// Chained writers

// Writer return the current writer used to write the response.
// Note that the returned writer is not necessarily a [http.ResponseWriter], as
// it can be replaced using SetWriter.
func (r *Response) Writer() io.Writer {
	return r.writer
}

// SetWriter set the writer used to write the response.
// This can be used to chain writers, for example to enable
// gzip compression, or for logging.
//
// The original [http.ResponseWriter] is always kept.
func (r *Response) SetWriter(writer io.Writer) {
	r.writer = writer
}

func (r *Response) close() error {
	if wr, ok := r.writer.(io.Closer); ok {
		return errwrap.New(wr.Close())
	}
	return nil
}

// --------------------------------------
// Accessors

// GetStatus return the response code for this request or 0 if not yet set.
func (r *Response) GetStatus() int {
	return r.status
}

// IsEmpty return true if nothing has been written to the response body yet.
func (r *Response) IsEmpty() bool {
	return r.empty
}

// IsHeaderWritten return true if the response header has been written.
// Once the response header is written, you cannot change the response status
// and headers anymore.
func (r *Response) IsHeaderWritten() bool {
	return r.wroteHeader
}

// GetError return the [*errwrap.Error] that occurred in the process of this response, or `nil`.
// The error can be set by calls to [Response.Error] or by the recovery middleware.
func (r *Response) GetError() *errwrap.Error {
	return r.err
}

// Size returns the number of bytes written to the response body.
func (r *Response) Size() int64 {
	return r.size
}

// --------------------------------------
// Write methods

// Status set the response status code.
// Calling this method a second time will have no effect.
func (r *Response) Status(status int) {
	if r.status == 0 {
		r.status = status
	}
}

// JSON write json data as a response.
// Also sets the "Content-Type" header automatically.
func (r *Response) JSON(responseCode int, data any, opts ...json.Options) {
	if !r.wroteHeader {
		r.responseWriter.Header().Set("Content-Type", "application/json; charset=utf-8")
		r.status = responseCode
	}

	if err := json.MarshalWrite(r, data, opts...); err != nil {
		panic(errwrap.NewSkip(err, 3))
	}
}

// String write a string as a response.
func (r *Response) String(responseCode int, message string) {
	if !r.wroteHeader {
		r.status = responseCode
	}
	if _, err := r.Write([]byte(message)); err != nil {
		panic(errwrap.NewSkip(err, 3))
	}
}

func (r *Response) writeFile(fs fs.StatFS, file string, disposition string) {
	f, err := fs.Open(file)
	if err != nil {
		r.Status(http.StatusNotFound)
		return
	}
	defer func() {
		_ = f.Close()
	}()
	stat, err := f.Stat()
	if err != nil || stat.IsDir() {
		r.Status(http.StatusNotFound)
		return
	}
	size := stat.Size()
	header := r.responseWriter.Header()

	contentType, _ := lo.Coalesce(header.Get("Content-Type"), "application/octet-stream")
	if header.Get("Content-Type") == "" {
		readSeeker, ok := f.(io.ReadSeeker)
		if size == 0 || !ok {
			contentType = fsutil.DetectContentTypeByExtension(file)
		} else {
			contentType, err = fsutil.DetectContentType(readSeeker, file)
			if err != nil {
				panic(errwrap.NewSkip(err, 4))
			}
		}
	}
	header.Set("Content-Disposition", disposition)
	header.Set("Content-Length", strconv.FormatInt(size, 10))
	header.Set("Content-Type", contentType)
	if _, err := io.Copy(r, f); err != nil {
		panic(errwrap.NewSkip(err, 4))
	}
}

// File write a file as an inline element.
// Automatically detects the file MIME type and sets the "Content-Type" header accordingly, unless a
// "Content-Type" header is already set.
// If the file doesn't exist, respond with status 404 Not Found.
// The given path can be relative or absolute.
//
// If you want the file to be sent as a download ("Content-Disposition: attachment"), use the [Response.Download] method instead.
func (r *Response) File(fs fs.StatFS, file string) {
	r.writeFile(fs, file, "inline")
}

// Download write a file as an attachment element.
// Automatically detects the file MIME type and sets the "Content-Type" header accordingly, unless a
// "Content-Type" header is already set.
// If the file doesn't exist, respond with status 404 Not Found.
// The given path can be relative or absolute.
//
// The "fileName" parameter defines the name the client will see. In other words, it sets the header "Content-Disposition" to
// "attachment; filename="${fileName}""
//
// If you want the file to be sent as an inline element ("Content-Disposition: inline"), use the [Response.File] method instead.
func (r *Response) Download(fs fs.StatFS, file string, fileName string) {
	r.writeFile(fs, file, fmt.Sprintf("attachment; filename=\"%s\"", fileName))
}

// Error handles generic errors.
//
// If the given error is a [ClientError], sets the status using [ClientError.Code]. If a non-empty
// [ClientError.Message] is available, a JSON response is generated from it. If the message is empty,
// nothing is written to the response so the status handling corresponding to the [ClientError.Code]
// can be executed.
// If the value given is a slice ([]any, []error or [][*errwrap.Error]), it is considered a client error
// only if all values in the slice are client errors. In that case, only the first one is picked.
//
// For any other type, the given error is wrapped using [errwrap.New].
// The error and its stacktrace are then written in the logs and a 500 response is generated (or previously
// defined status code using [Response.Status]).
//
// If debugging is enabled in the config, a JSON response with the error message is generated.
//
// If debugging is not enabled, only the status code is set, which means you can still
// write to the response, or use your error status handler.
func (r *Response) Error(err any) {
	if r.handleClientError(err) {
		return
	}

	e := errwrap.NewSkip(err, 3) // Skipped: runtime.Callers, NewSkip, this func
	slogx.FromContext(r.request.Context()).Error(e)
	r.error(e)
}

func (r *Response) error(err any) {
	e := errwrap.NewSkip(err, 3) // Skipped: runtime.Callers, NewSkip, this func
	if e != nil {
		r.err = e.(*errwrap.Error)
	} else {
		r.err = nil
	}

	if r.server.debug && r.IsEmpty() && !r.Hijacked() {
		status := http.StatusInternalServerError
		if r.status != 0 {
			status = r.status
		}
		r.JSON(status, map[string]any{"error": e})
		return
	}

	// Don't set r.empty to false to let error status handler process the error
	r.Status(http.StatusInternalServerError)
}

func (r *Response) handleClientError(err any) bool {
	e, ok := err.(error)
	if !ok {
		return r.handleClientErrorSlice(err)
	}
	clientErr, ok := errors.AsType[ClientError](e)
	if !ok {
		return false
	}
	r.Status(clientErr.Code())
	message := clientErr.Message()
	if message == "" {
		// No message, let the status handler process it.
		return true
	}

	r.JSON(clientErr.Code(), map[string]any{"error": message})
	return true
}

func isClientError(e any) bool {
	err, ok := e.(error)
	if !ok {
		return false
	}
	_, ok = errors.AsType[ClientError](err)
	return ok
}

func (r *Response) handleClientErrorSlice(errSlice any) bool {
	// For slices of errors, we check that ALL errors are client errors
	// and take the first one. This avoids internal server errors from
	// being shadowed by a client error.
	switch errs := errSlice.(type) {
	case []error:
		onlyClientErrors := lo.EveryBy(errs, func(e error) bool { return isClientError(e) })
		if !onlyClientErrors || len(errs) == 0 {
			return false
		}
		return r.handleClientError(errs[0])
	case []*errwrap.Error:
		onlyClientErrors := lo.EveryBy(errs, func(e *errwrap.Error) bool { return isClientError(e) })
		if !onlyClientErrors || len(errs) == 0 {
			return false
		}
		return r.handleClientError(errs[0])
	case []any:
		onlyClientErrors := lo.EveryBy(errs, isClientError)
		if !onlyClientErrors || len(errs) == 0 {
			return false
		}
		return r.handleClientError(errs[0])
	}
	return false
}
