package ui

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Shell contains application-neutral chrome data for one rendered page.
type Shell struct {
	Language        string
	Title           string
	ProductName     string
	ProductSubtitle string
	BrandURL        string
	BodyClass       string
	Stylesheets     []string
	// Scripts are same-origin classic script URLs, such as an htmx build. They
	// load deferred, in order, in the shared head. The application serves
	// them and owns their content.
	Scripts []string
	// Favicon is a same-origin icon URL rendered as <link rel="icon"> in the
	// shared head; empty emits no link. The application serves the file and
	// owns its content type and versioning.
	Favicon            string
	AutoRefreshSeconds int
	Status             *Status
	Navigation         []NavigationGroup
	User               *User
	Labels             ShellLabels
	Header             Header
	Footer             Footer
	Alpha              bool
	// Layout places the primary navigation; the zero value is the sidebar.
	Layout Layout
	// Meta describes the page to search engines, link previews and assistants
	// in the shared head; the zero value emits nothing.
	Meta Meta
}

// Meta is the page description the shared head publishes for search engines,
// link previews and assistants. Open Graph and Twitter card tags are emitted
// when Description or CanonicalURL is set; og:title is the shell title and
// og:site_name the product name.
type Meta struct {
	// Description summarizes the page: <meta name="description"> and og:description.
	Description string
	// CanonicalURL is the page's preferred absolute http(s) URL:
	// <link rel="canonical"> and og:url.
	CanonicalURL string
	// Robots is a meta robots directive such as "noindex, follow"; empty emits none.
	Robots string
	// Type is the Open Graph type, such as "article"; empty means "website".
	Type string
	// ImageURL is an absolute http(s) preview image: og:image and a large
	// Twitter card.
	ImageURL string
	// StructuredData holds JSON-LD objects; each is marshaled into its own
	// <script type="application/ld+json"> block.
	StructuredData []any
}

// Layout is where the shell places the brand and the primary navigation.
type Layout string

const (
	// LayoutSidebar is a column beside the page listing every group's
	// links (body class layout-sidebar). It is the zero value.
	LayoutSidebar Layout = ""
	// LayoutTopbar is a bar above the page (body class layout-topbar). Each
	// navigation group is a menu: its label (a link to the group's URL, or
	// a button without one) and a panel (.nav-menu-panel) holding its links
	// with their descriptions. The active group's links are also listed in
	// a sidebar beside the page (.app-subnav), so moving between the pages
	// of one section never goes through the top bar.
	// The shell ships no script; the application's stylesheet opens the
	// panel, for example on .nav-menu:hover and .nav-menu:focus-within, so
	// a pointer, a tap (which focuses the button) and Tab all reach it.
	LayoutTopbar Layout = "topbar"
)

// Topbar reports whether the shell renders the top-bar layout.
func (s Shell) Topbar() bool { return s.Layout == LayoutTopbar }

// Section is the reader's navigation group, the first active one, which
// the top-bar layout lists in its sidebar; nil when no group is active.
func (s Shell) Section() *NavigationGroup {
	for i := range s.Navigation {
		if s.Navigation[i].Active() {
			return &s.Navigation[i]
		}
	}
	return nil
}

// ShellLabels contains consumer-localizable text owned by the shared chrome.
// Empty fields use English defaults.
type ShellLabels struct {
	SkipToContent     string
	PrimaryNavigation string
	SignOut           string
}

func (l ShellLabels) withDefaults() ShellLabels {
	if l.SkipToContent == "" {
		l.SkipToContent = "Skip to content"
	}
	if l.PrimaryNavigation == "" {
		l.PrimaryNavigation = "Primary navigation"
	}
	if l.SignOut == "" {
		l.SignOut = "Sign out"
	}
	return l
}

type Status struct {
	Label  string
	Title  string
	Detail string
	Online bool
}

type NavigationGroup struct {
	Label       string
	AriaLabel   string
	Collapsible bool
	Count       string
	Items       []NavigationItem
	// URL makes the group's top-bar label a link (usually to its first
	// page); without it the label is a button that only opens the menu.
	URL string
	// Current marks the group as the reader's section when no item is the
	// current page, such as a drill-down page beneath one of its entries.
	Current bool
}

// Active reports whether the group is the reader's section: it is Current
// or holds the current page. A top-bar menu marks it, and the top-bar layout
// lists its items in the sidebar.
func (g NavigationGroup) Active() bool {
	if g.Current {
		return true
	}
	for _, item := range g.Items {
		if item.hasActive() {
			return true
		}
	}
	return false
}

type NavigationItem struct {
	Label string
	URL   string
	// Description is one line shown under the label in a top-bar menu
	// panel; the sidebar does not render it.
	Description    string
	Class          string
	Code           string
	Count          string
	CountAriaLabel string
	Active         bool
	Children       []NavigationItem
}

type User struct {
	DisplayName  string
	RoleLabel    string
	Initial      string
	AvatarURL    string
	ProfileURL   string
	LogoutURL    string
	LogoutFields []HiddenField
	Active       bool
}

// HiddenField carries application-owned form state such as a CSRF token.
type HiddenField struct{ Name, Value string }

type (
	Header struct{ Context, Title, Status string }
	Footer struct {
		Primary, Secondary string
		Links              []FooterLink
	}

	// FooterLink is one footer navigation entry.
	FooterLink struct {
		Label    string
		URL      string
		External bool // opens in a new tab
	}
)

func (s Shell) Validate() error {
	if strings.TrimSpace(s.Title) == "" {
		return fmt.Errorf("UI shell title is required")
	}
	if strings.TrimSpace(s.ProductName) == "" {
		return fmt.Errorf("UI shell product name is required")
	}
	if s.AutoRefreshSeconds < 0 {
		return fmt.Errorf("UI shell refresh interval must not be negative")
	}
	if s.Layout != LayoutSidebar && s.Layout != LayoutTopbar {
		return fmt.Errorf("UI shell layout %q is unknown", s.Layout)
	}
	if err := validateSameOriginPath("brand", s.BrandURL, true); err != nil {
		return err
	}
	for _, stylesheet := range s.Stylesheets {
		if err := validateSameOriginPath("stylesheet", stylesheet, false); err != nil {
			return err
		}
	}
	for _, script := range s.Scripts {
		if err := validateSameOriginPath("script", script, false); err != nil {
			return err
		}
	}
	if err := validateSameOriginPath("favicon", s.Favicon, true); err != nil {
		return err
	}
	if s.User != nil {
		if err := validateSameOriginPath("avatar", s.User.AvatarURL, true); err != nil {
			return err
		}
		if err := validateSameOriginPath("profile", s.User.ProfileURL, false); err != nil {
			return err
		}
		if err := validateSameOriginPath("logout", s.User.LogoutURL, false); err != nil {
			return err
		}
		for _, field := range s.User.LogoutFields {
			if strings.TrimSpace(field.Name) == "" {
				return fmt.Errorf("UI shell logout field name is required")
			}
		}
	}
	for _, group := range s.Navigation {
		if err := validateSameOriginPath("navigation group", group.URL, true); err != nil {
			return err
		}
		for _, item := range group.Items {
			if err := validateNavigationItem(item); err != nil {
				return err
			}
		}
	}
	return s.Meta.validate()
}

func (m Meta) validate() error {
	if err := validateAbsoluteHTTPURL("canonical", m.CanonicalURL); err != nil {
		return err
	}
	if err := validateAbsoluteHTTPURL("preview image", m.ImageURL); err != nil {
		return err
	}
	for i, data := range m.StructuredData {
		if _, err := json.Marshal(data); err != nil {
			return fmt.Errorf("UI shell structured data %d is not JSON: %w", i, err)
		}
	}
	return nil
}

// validateAbsoluteHTTPURL accepts an empty value or an absolute http(s) URL with a host.
func validateAbsoluteHTTPURL(kind, value string) error {
	if value == "" {
		return nil
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return fmt.Errorf("UI shell %s URL must be an absolute http(s) URL", kind)
	}
	return nil
}

func (item NavigationItem) hasActive() bool {
	if item.Active {
		return true
	}
	for _, child := range item.Children {
		if child.hasActive() {
			return true
		}
	}
	return false
}

func validateNavigationItem(item NavigationItem) error {
	if strings.TrimSpace(item.Label) == "" {
		return fmt.Errorf("UI shell navigation label is required")
	}
	if err := validateSameOriginPath("navigation", item.URL, false); err != nil {
		return fmt.Errorf("UI shell navigation URL for %q must be a same-origin absolute path", item.Label)
	}
	for _, child := range item.Children {
		if err := validateNavigationItem(child); err != nil {
			return err
		}
	}
	return nil
}

func validateSameOriginPath(kind, value string, allowEmpty bool) error {
	if allowEmpty && value == "" {
		return nil
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.User != nil || parsed.Opaque != "" ||
		!strings.HasPrefix(parsed.Path, "/") || strings.HasPrefix(parsed.Path, "//") || strings.Contains(parsed.Path, `\`) {
		return fmt.Errorf("UI shell %s URL must be a same-origin absolute path", kind)
	}
	return nil
}
