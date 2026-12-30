package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Page struct {
	Query               string
	Limit, Offset, Days int
}

func ReadPage(r *http.Request) (Page, bool) {
	v := r.URL.Query()
	number := func(key string, fallback, max int) int {
		if !v.Has(key) {
			return fallback
		}
		n, err := strconv.Atoi(v.Get(key))
		if err != nil || n < 0 || n > max {
			return -1
		}
		return n
	}
	page := number("page", 1, 1000000)
	p := Page{Query: strings.TrimSpace(v.Get("q")), Limit: number("limit", 20, 100), Days: number("days", 0, 3650)}
	p.Offset = (page - 1) * p.Limit
	return p, page > 0 && p.Limit > 0 && p.Days >= 0 && utf8.ValidString(p.Query) && utf8.RuneCountInString(p.Query) <= 200
}
