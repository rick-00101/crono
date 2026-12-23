package main

import "testing"

func TestSiteURL(t *testing.T) {
	for _, c := range []struct {
		site, render, want string
		bad                bool
	}{
		{},
		{site: "https://example.com/", want: "https://example.com"},
		{render: "https://crono.onrender.com", want: "https://crono.onrender.com"},
		{site: "https://example.com", render: "https://crono.onrender.com", want: "https://example.com"},
		{site: "example.com", bad: true},
		{site: "https://example.com/app", bad: true},
	} {
		t.Setenv("SITE_URL", c.site)
		t.Setenv("RENDER_EXTERNAL_URL", c.render)
		if got, err := siteURL(); got != c.want || (err != nil) != c.bad {
			t.Errorf("%+v: got %q, %v", c, got, err)
		}
	}
}
