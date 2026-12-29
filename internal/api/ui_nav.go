package api

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Easy5GCore/EasyDNS/internal/auth"

	"github.com/Easy5GCore/EasyDNS/internal/configengine"
	"github.com/Easy5GCore/EasyDNS/web"
)

// The navigation manifest (GET /ui/nav): the sidebar's pages, for a console
// (EasyManager) that shows them in its own navigation. The definition is
// web/src/lib/nav.json, which the UI's sidebar draws from too.

// NavItem is one page of the sidebar.
type NavItem struct {
	Path       string    `json:"path" doc:"The page's path in the UI, without a base path; empty for a group that only holds children" example:"/zones"`
	Label      string    `json:"label" example:"Zones"`
	Icon       string    `json:"icon" doc:"A lucide icon name" example:"Globe"`
	Permission string    `json:"permission,omitempty" doc:"The permission that shows the page (absent: any signed-in user)" example:"dns.read"`
	Scope      string    `json:"scope" enum:"pair,node" doc:"pair: the same on both nodes of an HA pair (open it on the active node); node: shows this node only (open it on the node you mean)"`
	Children   []NavItem `json:"children,omitempty" doc:"A group's pages, or a page's sections (the first has the page's bare path, the others add ?tab=<id>)"`
}

// NavSection is a titled group of pages.
type NavSection struct {
	ID    string    `json:"id" example:"dns"`
	Title string    `json:"title" example:"DNS"`
	Items []NavItem `json:"items"`
}

// NavManifest is the sidebar as data.
type NavManifest struct {
	Product  string       `json:"product" example:"easydns"`
	Sections []NavSection `json:"sections"`
}

type navDef struct {
	Product  string `json:"product"`
	Sections []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Items []struct {
			Path       string `json:"path"`
			Label      string `json:"label"`
			Icon       string `json:"icon"`
			Permission string `json:"permission"`
			Scope      string `json:"scope"`
			Sections   []struct {
				ID         string `json:"id"`
				Label      string `json:"label"`
				Permission string `json:"permission"`
			} `json:"sections"`
		} `json:"items"`
	} `json:"sections"`
	Components struct {
		ID         string `json:"id"`
		Title      string `json:"title"`
		Permission string `json:"permission"`
		Scope      string `json:"scope"`
		PathPrefix string `json:"pathPrefix"`
		Groups     []struct {
			Key     string   `json:"key"`
			Title   string   `json:"title"`
			Icon    string   `json:"icon"`
			Members []string `json:"members"`
		} `json:"groups"`
		OtherGroup struct {
			Key   string `json:"key"`
			Title string `json:"title"`
			Icon  string `json:"icon"`
		} `json:"otherGroup"`
		MemberIcons map[string]string `json:"memberIcons"`
	} `json:"components"`
}

func loadNavDef() (*navDef, error) {
	var d navDef
	if err := json.Unmarshal(web.NavJSON, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// BuildNav makes the manifest from the sidebar definition and the managed
// components (the Components section is dynamic: its entries are the
// components this node manages, grouped as the sidebar groups them).
func BuildNav(comps []configengine.Component) (*NavManifest, error) {
	d, err := loadNavDef()
	if err != nil {
		return nil, err
	}
	m := &NavManifest{Product: d.Product, Sections: []NavSection{}}
	for _, s := range d.Sections {
		sec := NavSection{ID: s.ID, Title: s.Title, Items: []NavItem{}}
		for _, it := range s.Items {
			item := NavItem{Path: it.Path, Label: it.Label, Icon: it.Icon, Permission: it.Permission, Scope: it.Scope}
			// The page's sections (its second navbar in the UI): the first, the default, is the page's bare path.
			for i, c := range it.Sections {
				path := it.Path
				if i > 0 {
					path += "?tab=" + c.ID
				}
				perm := c.Permission
				if perm == "" {
					perm = it.Permission
				}
				item.Children = append(item.Children, NavItem{Path: path, Label: c.Label, Icon: it.Icon, Permission: perm, Scope: it.Scope})
			}
			sec.Items = append(sec.Items, item)
		}
		m.Sections = append(m.Sections, sec)
	}
	c := d.Components
	byName := map[string]configengine.Component{}
	for _, comp := range comps {
		byName[comp.Name] = comp
	}
	known := map[string]bool{}
	entry := func(name, icon string) NavItem {
		if ic, ok := c.MemberIcons[name]; ok {
			icon = ic
		}
		return NavItem{Path: c.PathPrefix + name, Label: byName[name].Title, Icon: icon, Permission: c.Permission, Scope: c.Scope}
	}
	sec := NavSection{ID: c.ID, Title: c.Title, Items: []NavItem{}}
	for _, g := range c.Groups {
		grp := NavItem{Label: g.Title, Icon: g.Icon, Permission: c.Permission, Scope: c.Scope, Children: []NavItem{}}
		for _, n := range g.Members {
			known[n] = true
			if _, ok := byName[n]; ok {
				grp.Children = append(grp.Children, entry(n, g.Icon))
			}
		}
		if len(grp.Children) > 0 {
			sec.Items = append(sec.Items, grp)
		}
	}
	grp := NavItem{Label: c.OtherGroup.Title, Icon: c.OtherGroup.Icon, Permission: c.Permission, Scope: c.Scope, Children: []NavItem{}}
	for _, comp := range comps {
		if !known[comp.Name] {
			grp.Children = append(grp.Children, entry(comp.Name, c.OtherGroup.Icon))
		}
	}
	if len(grp.Children) > 0 {
		sec.Items = append(sec.Items, grp)
	}
	if len(sec.Items) > 0 {
		m.Sections = append(m.Sections, sec)
	}
	return m, nil
}

func (s *Server) registerUINav() {
	huma.Register(s.api, huma.Operation{OperationID: "getUINav", Method: http.MethodGet, Path: "/ui/nav", Tags: []string{"ui"},
		Summary: "The sidebar's pages, as data (for a console that embeds this UI)",
		Description: "Sections of pages with each page's path (in the UI, without any base path), label, lucide icon name, the permission that shows it, " +
			"and its scope: pair pages are the same on both nodes of an HA pair, node pages show the node you open them on. " +
			"Only the pages the caller's permissions allow are listed (a via-owner session sees what its mapped role allows). The Components section is dynamic: groups (empty path) whose children are the components this node manages. Any signed-in user; " +
			"each item's permission says what shows it."},
		func(ctx context.Context, _ *struct{}) (*struct{ Body *NavManifest }, error) {
			p, err := require(ctx, "")
			if err != nil {
				return nil, err
			}
			var comps []configengine.Component
			if s.d.Config2 != nil {
				comps = s.d.Config2.Components()
			}
			m, err := BuildNav(comps)
			if err != nil {
				return nil, s.internal(err)
			}
			return &struct{ Body *NavManifest }{Body: m.Visible(p.Can)}, nil
		})
}

// Visible is the manifest with only the pages can allows (an item without a
// permission stays); a group left without children, and a section left
// without items, go too.
func (m *NavManifest) Visible(can func(auth.Permission) bool) *NavManifest {
	var keep func(items []NavItem) []NavItem
	keep = func(items []NavItem) []NavItem {
		out := []NavItem{}
		for _, it := range items {
			if it.Permission != "" && !can(auth.Permission(it.Permission)) {
				continue
			}
			if len(it.Children) > 0 {
				it.Children = keep(it.Children)
				if len(it.Children) == 0 {
					continue
				}
			}
			out = append(out, it)
		}
		return out
	}
	v := &NavManifest{Product: m.Product, Sections: []NavSection{}}
	for _, s := range m.Sections {
		if items := keep(s.Items); len(items) > 0 {
			v.Sections = append(v.Sections, NavSection{ID: s.ID, Title: s.Title, Items: items})
		}
	}
	return v
}
