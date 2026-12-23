package goyave

import (
	"errors"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"time"

	"maps"
	"slices"

	"github.com/samber/lo"
	"goyave.dev/goyave/v6/cors"
	"goyave.dev/goyave/v6/internal/otel"
	"goyave.dev/goyave/v6/slogx"
	"goyave.dev/goyave/v6/util/errwrap"
)

type MetaCORS struct{}

type metaWriteTimeout struct{}
type metaReadTimeout struct{}

// Special route names
const (
	RouteMethodNotAllowed    = "goyave.method-not-allowed"
	RouteNotFound            = "goyave.not-found"
	RouteUnsupportedProtocol = "goyave.unsupported-protocol"
)

var (
	errMatchMethodNotAllowed = errors.New("method not allowed for this route")
	errMatchNotFound         = errors.New("no match for this URI")

	methodNotAllowedRoute = newRoute(func(response *Response, _ *Request) {
		response.Status(http.StatusMethodNotAllowed)
	}, RouteMethodNotAllowed)
	notFoundRoute = newRoute(func(response *Response, _ *Request) {
		response.Status(http.StatusNotFound)
	}, RouteNotFound)
	unsupportedProtocolRoute = newRoute(nil, RouteNotFound)
)

// Handler responds to an HTTP request.
//
// The given [Response] and [Request] value should not
// be used outside of the context of an HTTP request. e.g.: passed to
// a goroutine or used after the finalization step in the request lifecycle.
type Handler func(response *Response, request *Request)

// NoOpHandler is a [Handler] that does nothing. It will result in an empty response
// with status [204 No Content].
// This can be used for healthcheck routes for example.
func NoOpHandler(_ *Response, _ *Request) {}

type routeMatcher interface {
	match(method string, match *routeMatch) bool
}

type routeMatch struct {
	route       *Route
	parameters  map[string]string
	err         error
	currentPath string
}

func (rm *routeMatch) mergeParams(params map[string]string) {
	if rm.parameters == nil {
		rm.parameters = params
		return
	}
	maps.Copy(rm.parameters, params)
}

func (rm *routeMatch) trimCurrentPath(fullMatch string) {
	length := len(fullMatch)
	rm.currentPath = rm.currentPath[length:]
}

// Router registers routes to be matched and executes a handler.
type Router struct {
	server         *Server
	parent         *Router
	statusHandlers map[int]StatusHandler
	namedRoutes    map[string]*Route
	regexCache     map[string]*regexp.Regexp
	Meta           map[any]any

	parameterizable
	middlewareHolder
	globalMiddleware *middlewareHolder

	prefix     string
	routes     []*Route
	subrouters []*Router

	slashCount int
}

var _ http.Handler = (*Router)(nil) // implements http.Handler
var _ routeMatcher = (*Router)(nil) // implements routeMatcher

// NewRouter create a new root-level Router that is pre-configured with core
// middleware (recovery and language), as well as status handlers
// for all standard HTTP status codes in the [400-511] range.
//
// You don't need to manually build your router using this function.
// This method can however be useful for external tooling that build
// routers without starting the HTTP server. Don't forget to call
// [Router.ClearRegexCache] when you are done registering routes.
func NewRouter(server *Server) *Router {
	router := &Router{
		server:         server,
		parent:         nil,
		prefix:         "",
		statusHandlers: make(map[int]StatusHandler, 41),
		namedRoutes:    make(map[string]*Route, 5),
		middleware:     nil,
		globalMiddleware: &middlewareHolder{
			middleware: make([]Middleware, 0, 2),
		},
		regexCache: make(map[string]*regexp.Regexp, 5),
		Meta:       make(map[any]any),
	}
	router.StatusHandler(&PanicStatusHandler{}, http.StatusInternalServerError)
	for i := http.StatusBadRequest; i <= http.StatusTeapot; i++ {
		router.StatusHandler(&ErrorStatusHandler{}, i)
	}
	router.StatusHandler(&ParseErrorStatusHandler{}, http.StatusBadRequest)
	router.StatusHandler(&ValidationStatusHandler{}, http.StatusUnprocessableEntity)
	for i := http.StatusLocked; i <= http.StatusUpgradeRequired; i++ {
		router.StatusHandler(&ErrorStatusHandler{}, i)
	}
	router.StatusHandler(&ErrorStatusHandler{}, http.StatusMisdirectedRequest, http.StatusPreconditionRequired, http.StatusTooManyRequests, http.StatusRequestHeaderFieldsTooLarge, 444, http.StatusUnavailableForLegalReasons) // 444 is a nginx status code. Indicates server to return no information to the client and close the connection immediately
	for i := http.StatusNotImplemented; i <= http.StatusLoopDetected; i++ {
		router.StatusHandler(&ErrorStatusHandler{}, i)
	}
	router.StatusHandler(&ErrorStatusHandler{}, http.StatusNotExtended, http.StatusNetworkAuthenticationRequired)
	router.GlobalMiddleware(&recoveryMiddleware{}, newLanguageMiddleware(server.Lang))
	return router
}

// ClearRegexCache set internal router's regex cache used for route parameters optimisation to nil
// so it can be garbage collected.
// This method is automatically called on [Server.Start].
func (r *Router) ClearRegexCache() {
	r.regexCache = nil
	for _, subrouter := range r.subrouters {
		subrouter.ClearRegexCache()
	}
}

// GetParent returns the parent Router of this router (can be `nil`).
func (r *Router) GetParent() *Router {
	return r.parent
}

// GetRoutes returns the list of routes belonging to this router.
func (r *Router) GetRoutes() []*Route {
	cpy := make([]*Route, len(r.routes))
	copy(cpy, r.routes)
	return cpy
}

// GetSubrouters returns the list of subrouters belonging to this router.
func (r *Router) GetSubrouters() []*Router {
	cpy := make([]*Router, len(r.subrouters))
	copy(cpy, r.subrouters)
	return cpy
}

// GetRoute get a named route.
// Returns nil if the route doesn't exist.
func (r *Router) GetRoute(name string) *Route {
	return r.namedRoutes[name]
}

// SetMeta attach a value to this router identified by the given key.
// It is recommended to use a named empty structure as a key.
//
// This value is inherited by all subrouters and routes, unless they override
// it at their level.
func (r *Router) SetMeta(key any, value any) *Router {
	r.Meta[key] = value
	return r
}

// RemoveMeta detach the meta value identified by the given key from this router.
// This doesn't remove meta using the same key from the parent routers.
func (r *Router) RemoveMeta(key any) *Router {
	delete(r.Meta, key)
	return r
}

// LookupMeta value identified by the given key. If not found in this router,
// the value is recursively fetched in the parent routers.
//
// Returns the value and `true` if found in the current router or one of the
// parent routers, `nil` and `false` otherwise.
func (r *Router) LookupMeta(key any) (any, bool) {
	val, ok := r.Meta[key]
	if ok {
		return val, ok
	}
	if r.parent != nil {
		return r.parent.LookupMeta(key)
	}
	return nil, false
}

// GlobalMiddleware apply one or more global middleware. Global middleware are
// executed for every request, including when the request doesn't match any route
// or if it results in "Method Not Allowed".
// These middleware are global to the main Router: they will also be executed for subrouters.
// Global Middleware are always executed first.
// Use global middleware for logging and rate limiting for example.
func (r *Router) GlobalMiddleware(middleware ...Middleware) *Router {
	r.globalMiddleware.middleware = append(r.globalMiddleware.middleware, middleware...)
	return r
}

// Middleware apply one or more middleware to the route group.
func (r *Router) Middleware(middleware ...Middleware) *Router {
	if r.middleware == nil {
		r.middleware = make([]Middleware, 0, 3)
	}
	r.middleware = append(r.middleware, middleware...)
	return r
}

// CORS set the CORS options for this route group.
// If the options are not `nil`, the CORS middleware is automatically added globally.
// To disable CORS for this router, subrouters and routes, give `nil` options.
// CORS can be re-enabled for subrouters and routes on a case-by-case basis
// using non-nil options.
func (r *Router) CORS(options *cors.Options) *Router {
	r.Meta[MetaCORS{}] = options
	if options == nil {
		return r
	}
	if !hasMiddleware[*corsMiddleware](r.globalMiddleware.middleware) {
		r.GlobalMiddleware(&corsMiddleware{})
	}
	return r
}

// StatusHandler set a handler for responses with an empty body.
// The handler will be automatically executed if the request's life-cycle reaches its end
// and nothing has been written in the response body.
//
// Multiple status codes can be given. The handler will be executed if one of them matches.
//
// This method can be used to define custom error handlers for example.
//
// Status handlers are inherited as a copy in sub-routers. Modifying a child's status handler
// will not modify its parent's.
//
// Codes in the 400 and 500 ranges have a default status handler.
func (r *Router) StatusHandler(handler StatusHandler, status int, additionalStatuses ...int) {
	r.statusHandlers[status] = handler
	for _, s := range additionalStatuses {
		r.statusHandlers[s] = handler
	}
}

// ServeHTTP dispatches the handler registered in the matched route.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	now := time.Now()
	if req.URL.Scheme != "" && req.URL.Scheme != "http" {
		// The server is requested using https, which we don't support
		// because it is recommended to host behind a reverse proxy.
		// Redirect to the configured proxy (or direct HTTP host).
		request := makeCleanRequest(req, now, unsupportedProtocolRoute, nil)
		response := NewResponse(r.server, request, w)
		r.startOTel(request)

		address := r.server.getProxyAddress() + req.URL.Path
		query := req.URL.Query()
		if len(query) != 0 {
			address += "?" + query.Encode()
		}
		http.Redirect(response, req, address, http.StatusPermanentRedirect)

		r.endOTel(request, response)
		requestPool.Put(request)
		responsePool.Put(response)
		return
	}

	match := routeMatch{currentPath: req.URL.Path}
	r.match(req.Method, &match)
	r.requestHandler(&match, w, req, now)
}

func (r *Router) startOTel(req *Request) {
	if r.server.otelTracer == nil {
		return
	}

	for _, f := range r.server.otelFilters {
		if !f(req) {
			return
		}
	}

	route := ""
	if req.Route != nil {
		route = req.Route.GetFullURI()
	}

	spanData := otel.SpanData{
		StartTime:   req.Now,
		Request:     req.httpRequest,
		Route:       route,
		Propagators: r.server.otelPropagators,
	}
	otelCtx := otel.StartSpan(req.Context(), r.server.otelTracer, spanData)
	req.WithContext(slogx.Context(otelCtx, slogx.FromContext(otelCtx)))
	// Span is finished after the [Router.ServeHTTP] method returns.
}

func (r *Router) endOTel(request *Request, response *Response) {
	var err error // Avoids nil of type *errwrap.Error comparison with nil of type error in the otel package
	if response.err != nil {
		err = response.err
	}
	if r.server.otelTracer != nil {
		otel.EndSpan(request.Context(), err, response.status)
	}
	if r.server.otelMeters != nil {
		r.server.otelMeters.RecordMetrics(request.Context(), otel.ServerMetricData{
			Request:         request.httpRequest,
			Route:           request.Route.GetFullURI(),
			ResponseStatus:  response.status,
			RequestSize:     request.BodySize(),
			ResponseSize:    response.size,
			RequestDuration: time.Since(request.Now),
			Error:           err,
		})
	}
}

// TODO export RouteMatch and add Match with string param function

func (r *Router) match(method string, match *routeMatch) bool {
	// Check if router itself matches
	var params []string
	if r.regex != nil {
		i := -1
		if len(match.currentPath) > 0 {
			// Ignore slashes in router prefix
			i = nthIndex(match.currentPath[1:], "/", r.slashCount) + 1
		}
		if i <= 0 {
			i = len(match.currentPath)
		}
		currentPath := match.currentPath[:i]
		params = r.regex.FindStringSubmatch(currentPath)
	} else {
		params = []string{""}
	}

	if params != nil {
		match.trimCurrentPath(params[0])
		if len(params) > 1 {
			match.mergeParams(r.makeParameters(params))
		}

		// Check in subrouters first
		for _, router := range r.subrouters {
			if router.match(method, match) {
				if router.prefix == "" && match.route == methodNotAllowedRoute {
					// This allows route groups with subrouters having empty prefix.
					continue
				}
				return true
			}
		}

		// Check if any route matches
		for _, route := range r.routes {
			if route.match(method, match) {
				return true
			}
		}
	}

	if errors.Is(match.err, errMatchMethodNotAllowed) {
		match.route = methodNotAllowedRoute
		return true
	}

	match.route = notFoundRoute
	// Return true if the subrouter matched so we don't turn back and check other subrouters
	return params != nil && len(params[0]) > 0
}

func nthIndex(str, substr string, n int) int {
	index := -1
	for range n {
		i := strings.Index(str, substr)
		if i == -1 || i == len(str) {
			return -1
		}
		index += i + 1
		str = str[i+1:]
	}
	return index
}

func (r *Router) makeParameters(match []string) map[string]string {
	return r.parameterizable.makeParameters(match, r.parameters)
}

// Subrouter create a new sub-router from this router.
// Use subrouters to create route groups and to apply middleware to multiple routes.
// CORS options are also inherited.
//
// Subrouters are matched before routes. For example, if you have a subrouter with a
// prefix "/{name}" and a route "/route", the "/route" will never match.
func (r *Router) Subrouter(prefix string) *Router {
	if prefix == "/" {
		prefix = ""
	}

	router := &Router{
		server:           r.server,
		parent:           r,
		prefix:           prefix,
		statusHandlers:   maps.Clone(r.statusHandlers),
		Meta:             make(map[any]any),
		namedRoutes:      r.namedRoutes,
		routes:           make([]*Route, 0, 5), // Typical CRUD has 5 routes
		middleware:       nil,
		globalMiddleware: r.globalMiddleware,
		regexCache:       r.regexCache,
	}
	if prefix != "" {
		router.compileParameters(router.prefix, false, r.regexCache)
		router.slashCount = strings.Count(prefix, "/")
	}
	r.subrouters = append(r.subrouters, router)
	return router
}

// Group create a new sub-router with an empty prefix.
func (r *Router) Group() *Router {
	return r.Subrouter("")
}

// Route register a new route.
//
// Multiple methods can be passed.
//
// If the route matches the "GET" method, the "HEAD" method is automatically added
// to the matcher if it's missing.
//
// If the router has the CORS middleware, the "OPTIONS" method is automatically added
// to the matcher if it's missing, so it allows preflight requests.
//
// Returns the generated route.
func (r *Router) Route(methods []string, uri string, handler Handler) *Route {
	return r.registerRoute(methods, uri, handler)
}

// Get registers a new route with the GET and HEAD methods.
func (r *Router) Get(uri string, handler Handler) *Route {
	return r.registerRoute([]string{http.MethodGet}, uri, handler)
}

// Post registers a new route with the POST method.
func (r *Router) Post(uri string, handler Handler) *Route {
	return r.registerRoute([]string{http.MethodPost}, uri, handler)
}

// Put registers a new route with the PUT method.
func (r *Router) Put(uri string, handler Handler) *Route {
	return r.registerRoute([]string{http.MethodPut}, uri, handler)
}

// Patch registers a new route with the PATCH method.
func (r *Router) Patch(uri string, handler Handler) *Route {
	return r.registerRoute([]string{http.MethodPatch}, uri, handler)
}

// Delete registers a new route with the DELETE method.
func (r *Router) Delete(uri string, handler Handler) *Route {
	return r.registerRoute([]string{http.MethodDelete}, uri, handler)
}

// Options registers a new route with the OPTIONS method.
func (r *Router) Options(uri string, handler Handler) *Route {
	return r.registerRoute([]string{http.MethodOptions}, uri, handler)
}

// Static serve a directory and its subdirectories of static resources.
// Set the "download" parameter to true if you want the files to be sent as an attachment
// instead of an inline element.
//
// If no file is given in the url, or if the given file is a directory, the handler will
// send the "index.html" file if it exists.
//
// As a precaution, all requests with a path containing a path segment in the form of ".", ".." are rejected with
// [http.StatusNotFound]. This ensures clients cannot access files outside of the given filesystem base directory.
// Paths containing  "\" or "//" are also rejected.
func (r *Router) Static(fs fs.StatFS, uri string, download bool) *Route {
	return r.registerRoute([]string{http.MethodGet}, uri+"{resource:.*}", staticHandler(fs, download))
}

func (r *Router) registerRoute(methods []string, uri string, handler Handler) *Route {
	methodsSlice := slices.Clone(methods)

	corsOptions, hasCORSOptions := r.LookupMeta(MetaCORS{})
	if hasCORSOptions && corsOptions != (*cors.Options)(nil) && !lo.Contains(methodsSlice, http.MethodOptions) {
		methodsSlice = append(methodsSlice, http.MethodOptions)
	}

	if lo.Contains(methodsSlice, http.MethodGet) && !lo.Contains(methodsSlice, http.MethodHead) {
		methodsSlice = append(methodsSlice, http.MethodHead)
	}

	if uri == "/" && r.parent != nil && !(r.prefix == "" && r.parent.parent == nil) {
		uri = ""
	}

	route := &Route{
		name:    "",
		uri:     uri,
		methods: methodsSlice,
		parent:  r,
		handler: handler,
		Meta:    make(map[any]any),
	}
	route.compileParameters(route.uri, true, r.regexCache)
	r.routes = append(r.routes, route)
	return route
}

// WriteTimeout define a write timeout for this router and subrouters. This overrides
// the global write timeout ([config.Server.WriteTimeoutMs]).
//
// The timeout starts once the request headers have been read, not on the first write.
//
// A zero or negative value is treated as "no timeout".
func (r *Router) WriteTimeout(d time.Duration) *Router {
	r.SetMeta(metaWriteTimeout{}, d)
	return r
}

// ReadTimeout define a read timeout for this router and subrouters. This overrides
// the global read timeout ([config.Server.ReadTimeoutMs]).
//
// The timeout starts once the request headers have been read, not on the first
// read of the body. Reading the headers is limited by the global [config.Server.ReadHeaderTimeoutMs].
//
// A zero or negative value is treated as "no timeout".
//
// This setting has no effect on requests without a body.
func (r *Router) ReadTimeout(d time.Duration) *Router {
	r.SetMeta(metaReadTimeout{}, d)
	return r
}

// Registrer qualifies a controller that registers its routes itself.
// It is required for controllers to implement this interface if you want
// to use [Router.Controller].
type Registrer interface {
	RegisterRoutes(router *Router)
}

// Controller register all routes for a controller implementing the [Registrer] interface.
// Automatically calls [Registrer.RegisterRoutes] on the given controller.
func (r *Router) Controller(controller Registrer) *Router {
	controller.RegisterRoutes(r)
	return r
}

func (r *Router) requestHandler(match *routeMatch, w http.ResponseWriter, rawRequest *http.Request, startTime time.Time) {
	request := makeCleanRequest(rawRequest, startTime, match.route, match.parameters)

	r.startOTel(request)

	writeTimeout, hasWriteTimeout := match.route.LookupMeta(metaWriteTimeout{})
	readTimeout, hasReadTimeout := match.route.LookupMeta(metaReadTimeout{})
	respCtrl := http.NewResponseController(w)
	if hasWriteTimeout {
		_ = respCtrl.SetWriteDeadline(timeoutDeadline(startTime, writeTimeout.(time.Duration)))
	}
	if hasReadTimeout && hasBody(rawRequest) {
		_ = respCtrl.SetReadDeadline(timeoutDeadline(startTime, readTimeout.(time.Duration)))
	}

	response := NewResponse(r.server, request, w)
	handler := match.route.handler

	// Route-specific middleware is executed after router middleware
	handler = match.route.applyMiddleware(handler)

	parent := match.route.parent
	for parent != nil {
		handler = parent.applyMiddleware(handler)
		parent = parent.parent
	}

	handler = r.globalMiddleware.applyMiddleware(handler)

	handler(response, request)

	if err := r.finalize(match, response, request); err != nil {
		slogx.FromContext(request.Context()).Error(err)
	}

	if !response.hijacked {
		requestPool.Put(request)
		responsePool.Put(response)
	}
}

func hasBody(req *http.Request) bool {
	if req.ContentLength == 0 {
		return false
	}
	if lcr, ok := req.Body.(*lazyCountReader); ok {
		return lcr.ReadCloser != http.NoBody
	}

	return req.Body != http.NoBody
}

func timeoutDeadline(start time.Time, d time.Duration) time.Time {
	if d <= 0 {
		return time.Time{}
	}
	return start.Add(d)
}

// finalize the request's life-cycle.
func (r *Router) finalize(match *routeMatch, response *Response, request *Request) error {
	if response.empty {
		if response.status == 0 {
			// If the response is empty, return status 204 to
			// comply with RFC 7231, 6.3.5
			response.Status(http.StatusNoContent)
		} else if response.err != nil && response.wroteHeader {
			// An error occurred after the response header has been written. We still want to execute the panic status handler.
			if statusHandler, ok := r.getStatusHandler(match, http.StatusInternalServerError); ok {
				statusHandler.Handle(response, request)
			}
		} else if statusHandler, ok := r.getStatusHandler(match, response.status); ok {
			// Status has been set but body is empty.
			// Execute status handler if exists.
			statusHandler.Handle(response, request)
		}
	} else if response.err != nil {
		// An error has occurred after a write. We still want to execute the panic status handler.
		if statusHandler, ok := r.getStatusHandler(match, http.StatusInternalServerError); ok {
			statusHandler.Handle(response, request)
		}
	}

	if !response.wroteHeader && !response.hijacked {
		response.WriteHeader(response.status)
	}

	r.endOTel(request, response)
	return errwrap.New(response.close())
}

func (r *Router) getStatusHandler(match *routeMatch, status int) (StatusHandler, bool) {
	if match.route.parent == nil {
		h, ok := r.statusHandlers[status]
		return h, ok
	}
	h, ok := match.route.parent.statusHandlers[status]
	return h, ok
}
