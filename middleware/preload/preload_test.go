package preload

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"goyave.dev/goyave/v6"
	"goyave.dev/goyave/v6/util/testutil"
)

type mockDTO struct {
	ID       int64
	Contents string
}

// preloadOverrideMiddleware fake middleware prefilling the ExtraResource
// so we can test the actual middleware behavior when the resource is already
// preloaded (for example if the middleware is applied twice or the resource)
// is preloaded by other means.
type preloadOverrideMiddleware struct {
	resource any
}

func (p *preloadOverrideMiddleware) Handle(next goyave.Handler) goyave.Handler {
	return func(response *goyave.Response, request *goyave.Request) {
		request.Extra[ExtraResource{}] = p.resource
		next(response, request)
	}
}

func TestRouteParam(t *testing.T) {
	cases := []struct {
		desc    string
		p       routeParam
		params  map[string]string
		want    any
		wantErr error
	}{
		{
			desc:    "IntID",
			p:       IntID("id"),
			params:  map[string]string{"id": "123"},
			want:    int64(123),
			wantErr: nil,
		},
		{
			desc:    "IntID_missing_param",
			p:       IntID("id"),
			params:  map[string]string{},
			want:    nil,
			wantErr: errNoParam,
		},
		{
			desc:    "IntID_cannot_parse",
			p:       IntID("id"),
			params:  map[string]string{"id": "abc"},
			want:    int64(0),
			wantErr: strconv.ErrSyntax,
		},
		{
			desc:    "UintID",
			p:       UintID("id"),
			params:  map[string]string{"id": "123"},
			want:    uint64(123),
			wantErr: nil,
		},
		{
			desc:    "UintID_missing_param",
			p:       UintID("id"),
			params:  map[string]string{},
			want:    nil,
			wantErr: errNoParam,
		},
		{
			desc:    "UintID_cannot_parse",
			p:       UintID("id"),
			params:  map[string]string{"id": "-1"},
			want:    uint64(0),
			wantErr: strconv.ErrSyntax,
		},
		{
			desc:    "StringID",
			p:       StringID("slug"),
			params:  map[string]string{"slug": "a1b2"},
			want:    "a1b2",
			wantErr: nil,
		},
		{
			desc:    "StringID_missing_param",
			p:       StringID("slug"),
			params:  map[string]string{"id": "a1b2"},
			want:    nil,
			wantErr: errNoParam,
		},
	}

	for _, c := range cases {
		t.Run(c.desc, func(t *testing.T) {
			v, err := c.p.get(c.params)
			assert.Equal(t, c.want, v)
			assert.ErrorIs(t, err, c.wantErr)
		})
	}
}

func TestRouteMeta(t *testing.T) {
	t.Run("Route", func(t *testing.T) {
		route := &goyave.Route{Meta: map[any]any{}}
		param := IntID("id")
		fn := func(_ context.Context, id int64) (*mockDTO, error) {
			return &mockDTO{
				ID:       id,
				Contents: "abc",
			}, nil
		}
		Resource(route, param, fn)

		assert.Equal(t, param, route.Meta[metaRouteParam{}])
		anyFn, ok := route.Meta[metaLoadFunction{}].(loadAnyFunction)
		require.True(t, ok)
		resource, err := anyFn(t.Context(), int64(123))
		require.NoError(t, err)
		wantResource, _ := fn(t.Context(), int64(123))
		assert.Equal(t, wantResource, resource)
	})

	t.Run("Router", func(t *testing.T) {
		router := &goyave.Router{Meta: map[any]any{}}
		param := IntID("id")
		fn := func(_ context.Context, id int64) (*mockDTO, error) {
			return &mockDTO{
				ID:       id,
				Contents: "abc",
			}, nil
		}
		Resource(router, param, fn)

		assert.Equal(t, param, router.Meta[metaRouteParam{}])
		anyFn, ok := router.Meta[metaLoadFunction{}].(loadAnyFunction)
		require.True(t, ok)
		resource, err := anyFn(t.Context(), int64(123))
		require.NoError(t, err)
		wantResource, _ := fn(t.Context(), int64(123))
		assert.Equal(t, wantResource, resource)
	})
}

func TestMiddleware(t *testing.T) {
	cases := []struct {
		desc              string
		uri               string
		loadFnError       error
		preloadedResource any
		wantResource      any
		wantStatus        int
	}{
		{
			desc:              "already_preloaded",
			uri:               "/resources/123",
			preloadedResource: &mockDTO{ID: 456, Contents: "hello world"},
			wantResource:      &mockDTO{ID: 456, Contents: "hello world"}, // the load fn returns 123/abc, this ensures the load fn is not used here.
			wantStatus:        http.StatusNoContent,
		},
		{
			desc:         "preload",
			uri:          "/resources/123",
			wantResource: &mockDTO{ID: 123, Contents: "abc"},
			wantStatus:   http.StatusNoContent,
		},
		{
			desc:         "invalid_id",
			uri:          "/resources/abc", // ParseInt syntax error
			wantResource: nil,
			wantStatus:   http.StatusNotFound,
		},
		{
			desc:         "no_meta",
			uri:          "/unrelated",
			wantResource: nil,
			wantStatus:   http.StatusNoContent,
		},
		{
			desc:         "no_route_param",
			uri:          "/resources/unrelated",
			wantResource: nil,
			wantStatus:   http.StatusNoContent,
		},
		{
			desc:         "preload_error",
			uri:          "/resources/123",
			loadFnError:  errors.New("test error"),
			wantResource: nil,
			wantStatus:   http.StatusInternalServerError,
		},
	}

	for _, c := range cases {
		t.Run(c.desc, func(t *testing.T) {
			s := testutil.NewTestServer(t, testutil.Options{})
			router := s.Router()
			if c.preloadedResource != nil {
				router.GlobalMiddleware(&preloadOverrideMiddleware{resource: c.preloadedResource})
			}
			m := NewMiddleware()
			router.GlobalMiddleware(m)
			router.Get("/unrelated", goyave.NoOpHandler) // Used to check how the middleware behaves when the route matched is irrelevant (no meta)
			subrouter := router.Subrouter("/resources")
			subrouter.Get("/unrelated", goyave.NoOpHandler) // Used to check how the middleware behaves when the route matched is irrelevant (no route param)
			subrouter.Get("/{id}", func(_ *goyave.Response, request *goyave.Request) {
				resource := request.Extra[ExtraResource{}]
				assert.Equal(t, c.wantResource, resource)
			})
			Resource(subrouter, IntID("id"), func(_ context.Context, id int64) (*mockDTO, error) {
				return &mockDTO{
					ID:       id,
					Contents: "abc",
				}, c.loadFnError
			})

			req := httptest.NewRequestWithContext(s.Context(), http.MethodGet, c.uri, nil)
			resp := s.TestRequest(req)
			assert.Equal(t, c.wantStatus, resp.StatusCode)
			_ = resp.Body.Close()
		})
	}
}
