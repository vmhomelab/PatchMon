package handler

import (
	"net/http"

	"github.com/PatchMon/PatchMon/server-source-code/internal/config"
)

// CommunityLink represents a single project link.
type CommunityLink struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Label string `json:"label"`
}

// CommunityLinksResponse is the response for GET /community/links.
type CommunityLinksResponse struct {
	Links []CommunityLink `json:"links"`
}

// The "github" link also offers users the source code of this version, which
// section 13 of the AGPL asks for. Keep it, and keep it visible before login.
var defaultCommunityLinks = []CommunityLink{
	{ID: "github", URL: "https://github.com/vmhomelab/PatchMon", Label: "Source Code"},
	{ID: "docs", URL: "https://github.com/vmhomelab/PatchMon/tree/main/docs", Label: "Documentation"},
	{ID: "github_issues", URL: "https://github.com/vmhomelab/PatchMon/issues", Label: "Report a Bug"},
}

// CommunityHandler handles project links (public).
type CommunityHandler struct {
	cfg *config.Config
}

// NewCommunityHandler creates a new community handler.
func NewCommunityHandler(cfg *config.Config) *CommunityHandler {
	return &CommunityHandler{cfg: cfg}
}

// GetLinks returns the project links for nav bar, login UI, and wizard.
// Public endpoint - no auth required.
func (h *CommunityHandler) GetLinks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		Error(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	links := append([]CommunityLink(nil), defaultCommunityLinks...)
	if h.cfg != nil && h.cfg.AdminMode && h.cfg.BillingPortalURL != "" {
		links = append(links, CommunityLink{
			ID:    "billing",
			URL:   h.cfg.BillingPortalURL,
			Label: "Manage membership",
		})
	}
	JSON(w, http.StatusOK, CommunityLinksResponse{Links: links})
}
