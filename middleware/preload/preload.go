package preload

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"goyave.dev/goyave/v6"
)

// ExtraResource key for [goyave.Request.Extra] used for storing the resources preloaded with the [Middleware] middleware.
type ExtraResource struct{}

const (
	// metaLoadFunction key for storing a [loadAnyFunction] as route/subrouter meta.
	metaLoadFunction = "preload.load_function"
	// metaRouteParam key for storing a [RouteParam] as route/subrouter meta.
	metaRouteParam = "preload.route_param"
)

var errNoParam = errors.New("route param not found")

// LoadFunction returns resource DTO (type T) by an identifying column (type K).
type LoadFunction[T, K any] func(ctx context.Context, id K) (T, error)

// loadAnyFunction takes `any` type of ID and returns `any` instead of the concrete
// type returned by the [LoadFunction].
//
// This is used by the [Middleware] because it doesn't know (and doesn't need to know)
// the concrete type of the preloaded resource. Using `any` allows a single instance of the
// middleware to exist instead of having to redefine it on each subrouter.
// Strong typing is still enforced since the route meta can only be applied with [Resource].
type loadAnyFunction func(ctx context.Context, id any) (any, error)

// loadAny wraps a [LoadFunction] for type T abstraction. Implementation of [loadAnyFunction].
func loadAny[T, K any](fn LoadFunction[T, K]) loadAnyFunction {
	return func(ctx context.Context, id any) (any, error) {
		return fn(ctx, id.(K))
	}
}

type routeParam interface {
	get(routeParams map[string]string) (any, error)
}

// RouteParam associates a route param name with a transform function.
// All route parameters are strings, but IDs are often numbers. Before passing a safe
// value to the [LoadFunction], the raw value needs to be converted to the expected type.
type RouteParam[K any] struct {
	// Transform takes the raw route param and transforms it into
	// the type of the expected type for the resource identifier.
	//
	// If this function returns an error, the record will be considered
	// non-existing and a Not Found error will be returned to the client.
	Transform func(raw string) (K, error)

	// Name the name of the route parameter identifying the requested resource.
	//
	// If there is no matching route param, the middleware is skipped.
	Name string
}

func (p RouteParam[K]) get(routeParams map[string]string) (any, error) {
	raw, ok := routeParams[p.Name]
	if !ok {
		return nil, errNoParam
	}
	return p.Transform(raw)
}

// IntID returns an `int64` [RouteParam].
func IntID(name string) *RouteParam[int64] {
	return &RouteParam[int64]{
		Name: name,
		Transform: func(raw string) (int64, error) {
			return strconv.ParseInt(raw, 10, 64)
		},
	}
}

// UintID returns an `uint64` [RouteParam].
func UintID(name string) *RouteParam[uint64] {
	return &RouteParam[uint64]{
		Name: name,
		Transform: func(raw string) (uint64, error) {
			return strconv.ParseUint(raw, 10, 64)
		},
	}
}

// StringID returns a `string` [RouteParam].
func StringID(name string) *RouteParam[string] {
	return &RouteParam[string]{
		Name: name,
		Transform: func(raw string) (string, error) {
			return raw, nil
		},
	}
}

// MetaHolder abstraction for [goyave.Route] or [goyave.Router].
type MetaHolder[T MetaHolder[T]] interface {
	SetMeta(key string, value any) T
}

// Resource applies meta on the given route or subrouter.
// The value must be a [LoadFunction] that returns the resource
// that is to be preloaded when the route or subrouter matches.
//
// This doesn't apply the [Middleware] to the route.
func Resource[T, K any, R MetaHolder[R]](route MetaHolder[R], routeParam *RouteParam[K], fn LoadFunction[T, K]) {
	route.SetMeta(metaRouteParam, routeParam)
	route.SetMeta(metaLoadFunction, loadAny(fn))
}

// Middleware preloads the requested resource and stores it
// in the [Request.Extra] with the key [ExtraResource].
//
// The resource is retrieved from the service set by [Resource] in the route meta.
// The id passed to that function is retrieved from the matched route parameters
// by its name ([RouteParam.Name]) and cleaned up with [RouteParam.Transform].
//
//	router.GlobalMiddleware(preload.NewMiddleware())
//	subrouter := router.Subrouter("/articles")
//	preload.Resource(subrouter, preload.IntID("id"), articleService.GetByID)
//
//	subrouter.Get("/{id:[0-9]+}", func(response *goyave.Response, request *goyave.Request) {
//		response.JSON(http.StatusOK, request.Extra[preload.ExtraResource{}])
//	})
//
// If the resource could not be found, blocks returns 404 Not Found.
//
// This middleware should be a global middleware placed relatively early in the chain:
// after authentication but before authorization.
type Middleware struct{}

// NewMiddleware creates a new [Middleware].
func NewMiddleware() *Middleware {
	return &Middleware{}
}

func (p *Middleware) Handle(next goyave.Handler) goyave.Handler {
	return func(response *goyave.Response, request *goyave.Request) {
		_, alreadyPreloaded := request.Extra[ExtraResource{}]
		if alreadyPreloaded {
			next(response, request)
			return
		}

		loadFn, routeParam := p.getMeta(request.Route)
		if loadFn == nil || routeParam == nil {
			next(response, request)
			return
		}

		id, err := routeParam.get(request.RouteParams)
		if errors.Is(err, errNoParam) {
			next(response, request)
			return
		}
		if err != nil {
			response.Status(http.StatusNotFound)
			return
		}

		resource, err := loadFn(request.Context(), id)
		if err != nil {
			response.Error(err)
			return
		}

		request.Extra[ExtraResource{}] = resource

		next(response, request)
	}
}

func (p *Middleware) getLoadFunction(route *goyave.Route) loadAnyFunction {
	raw, ok := route.LookupMeta(metaLoadFunction)
	if !ok {
		return nil
	}

	loadFn, ok := raw.(loadAnyFunction)
	if !ok {
		return nil
	}
	return loadFn
}

func (p *Middleware) getRouteParam(route *goyave.Route) routeParam {
	raw, ok := route.LookupMeta(metaRouteParam)
	if !ok {
		return nil
	}

	routeParam, ok := raw.(routeParam)
	if !ok {
		return nil
	}
	return routeParam
}

func (p *Middleware) getMeta(route *goyave.Route) (loadAnyFunction, routeParam) {
	loadFn := p.getLoadFunction(route)
	routeParam := p.getRouteParam(route)
	return loadFn, routeParam
}
