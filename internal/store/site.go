// Site: the one record with the site's name, logo, favicon, link preview and colors (SITE_RND §2).
package store

import "time"

const opSite = "site"

// Site holds what the admin changed; an empty field means the mockup default.
type Site struct {
	Name        string `json:"name,omitempty"`
	Highlight   string `json:"highlight,omitempty"`
	Tagline     string `json:"tagline,omitempty"`
	Description string `json:"description,omitempty"`

	Logo     string `json:"logo,omitempty"` // file names under var/site
	LogoOnly bool   `json:"logo_only,omitempty"`
	Favicon  string `json:"favicon,omitempty"`
	OGImage  string `json:"og_image,omitempty"`

	AccentStrict     string `json:"accent_strict,omitempty"` // #rrggbb
	AccentRetroLight string `json:"accent_retro_light,omitempty"`
	AccentRetroDark  string `json:"accent_retro_dark,omitempty"`

	Skin  string `json:"skin,omitempty"`  // strict | retro
	Theme string `json:"theme,omitempty"` // auto | dark | light
	Lock  bool   `json:"lock,omitempty"`

	Updated time.Time `json:"updated,omitzero"`
	By      int64     `json:"by,omitempty"`
}

func (s *Store) applySite(x *Site) { s.st.Site = x }

// Site returns the current settings (zero value before the first save).
func (s *Store) Site() Site {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.st.Site == nil {
		return Site{}
	}
	return *s.st.Site
}

// PutSite replaces the settings; by is the admin who saved them.
func (s *Store) PutSite(x Site, by int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	x.Updated, x.By = s.now().UTC(), by
	return s.commit(opSite, &x)
}
