package platform

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const PageSize = 20

type NamedItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type PageResult[T any] struct {
	Items []T    `json:"items"`
	More  bool   `json:"more"`
	Pages int    `json:"pages,omitempty"`
	Total *int64 `json:"total,omitempty"` // 上游给出总条数时才返回，供列表页展示筛选结果总量
}

type WirePage[T any] struct {
	Items []T    `json:"items"`
	Pages *int   `json:"pages"`
	Total *int64 `json:"total"`
}

func WindowPage[T any](items []T) PageResult[T] {
	if len(items) > PageSize {
		return PageResult[T]{Items: items[:PageSize], More: true}
	}
	return PageResult[T]{Items: items}
}

func RequestedPage(r *http.Request) (int, error) {
	raw := r.URL.Query().Get("page")
	if raw == "" {
		return 1, nil
	}
	page, err := strconv.Atoi(raw)
	if err != nil || page < 1 || page > 10000 {
		return 0, Fail(400, "invalid_input")
	}
	return page, nil
}

func ListQuery(r *http.Request, names ...string) (int, url.Values, error) {
	page, err := RequestedPage(r)
	if err != nil {
		return 0, nil, err
	}
	params := url.Values{}
	for _, name := range names {
		value := strings.TrimSpace(r.URL.Query().Get(name))
		if len(value) > 100 {
			return 0, nil, Fail(400, "invalid_input")
		}
		if value != "" {
			params.Set(name, value)
		}
	}
	return page, params, nil
}

func QueryPage[T any, V any](ctx context.Context, c ServiceClient, token, path string, page int, query url.Values, project func(T) (V, error)) (PageResult[V], error) {
	if query == nil {
		query = url.Values{}
	}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(PageSize))
	input, err := Upstream[WirePage[T]](ctx, c, "GET", path+"?"+query.Encode(), token, "", "", nil)
	if err != nil {
		return PageResult[V]{}, err
	}
	if input.Total != nil && *input.Total < 0 {
		return PageResult[V]{}, Fail(502, "invalid_upstream")
	}
	pages := -1
	if input.Pages != nil {
		pages = *input.Pages
	} else if input.Total != nil {
		pages = int((*input.Total + int64(PageSize) - 1) / int64(PageSize))
	}
	if pages < 0 || len(input.Items) > PageSize {
		return PageResult[V]{}, Fail(502, "invalid_upstream")
	}
	items, err := ProjectList(input.Items, project)
	return PageResult[V]{Items: items, More: page < pages, Pages: pages, Total: input.Total}, err
}

func ProjectList[T any, V any](input []T, project func(T) (V, error)) ([]V, error) {
	out := make([]V, 0, len(input))
	for _, item := range input {
		value, err := project(item)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, nil
}

func PathID(r *http.Request, key string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(key), 10, 64)
	if err != nil || id < 1 {
		return 0, Fail(400, "invalid_input")
	}
	return id, nil
}

// IsFleetSegmentID validates fleet URL/API identifier segments using the exact
// pattern enforced by the frontend router (web/src/app/route.ts: fleetSegmentID).
func IsFleetSegmentID(raw string) bool {
	if len(raw) == 0 || len(raw) > 128 {
		return false
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if i == 0 {
			if !isAlnum {
				return false
			}
			continue
		}
		if !isAlnum && c != '.' && c != '_' && c != ':' && c != '-' {
			return false
		}
	}
	return true
}

// ParseFleetID validates a fleet string identifier (site_key, object ID, or plan/command ID).
func ParseFleetID(raw string) (string, error) {
	if !IsFleetSegmentID(raw) {
		return "", Fail(http.StatusBadRequest, "invalid_input")
	}
	return raw, nil
}

// PathFleetID validates a fleet path segment parameter.
func PathFleetID(r *http.Request, key string) (string, error) {
	if r == nil {
		return "", Fail(http.StatusBadRequest, "invalid_input")
	}
	return ParseFleetID(r.PathValue(key))
}

// ParsePositiveIDString strictly parses a canonical positive decimal string ID
// (non-empty, digits only, no leading zero, fits in positive int64).
func ParsePositiveIDString(raw string) (int64, error) {
	if !IsFleetSegmentID(raw) || raw[0] == '0' {
		return 0, Fail(http.StatusBadRequest, "invalid_input")
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, Fail(http.StatusBadRequest, "invalid_input")
	}
	return id, nil
}

func RequiredID(id int64) error {
	if id < 1 {
		return Fail(502, "invalid_upstream")
	}
	return nil
}

func ParseNonNegativeID(raw string) (int64, error) {
	if raw == "0" {
		return 0, nil
	}
	var id int64
	for _, ch := range raw {
		if ch < '0' || ch > '9' {
			return 0, Fail(400, "invalid_input")
		}
		id = id*10 + int64(ch-'0')
		if id > 1_000_000_000_000 {
			return 0, Fail(400, "invalid_input")
		}
	}
	if raw == "" {
		return 0, Fail(400, "invalid_input")
	}
	return id, nil
}
