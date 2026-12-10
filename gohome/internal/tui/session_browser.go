package tui

import (
	"fmt"
	"slices"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/session"
)

type SessionBrowserComponent struct {
	*SelectListComponent
	listings []session.Listing
}

func listingToItem(l session.Listing) SelectItem {
	label := l.Title
	if label == "" {
		label = l.ID
	}
	// The title comes from the first user message, so control sequences are
	// removed before display.
	label = sanitizeText(label)
	if VisualWidth(label) > 40 {
		label = TruncateText(label, 40)
	}
	return SelectItem{
		Value:       l.ID,
		Label:       label,
		Description: relativeTime(l.LastActive),
	}
}

func listingsToItems(listings []session.Listing) []SelectItem {
	items := make([]SelectItem, len(listings))
	for i, l := range listings {
		items[i] = listingToItem(l)
	}
	return items
}

func NewSessionBrowser(listings []session.Listing) *SessionBrowserComponent {
	sb := &SessionBrowserComponent{
		SelectListComponent: NewSelectList(listingsToItems(listings), nil),
		listings:            listings,
	}
	sb.FitLabel = true
	return sb
}

func (sb *SessionBrowserComponent) SetOnSelect(fn func(id string)) {
	sb.onSelect = func(item SelectItem) {
		fn(item.Value)
	}
}

func (sb *SessionBrowserComponent) SetOnCancel(fn func()) {
	sb.onCancel = fn
}

func (sb *SessionBrowserComponent) SetOnDelete(fn func(listing session.Listing) bool) {
	sb.onDelete = func(item SelectItem) {
		i := slices.IndexFunc(sb.listings, func(l session.Listing) bool { return l.ID == item.Value })
		if i < 0 || !fn(sb.listings[i]) {
			return
		}
		remaining := slices.DeleteFunc(slices.Clone(sb.listings), func(l session.Listing) bool { return l.ID == item.Value })
		sb.listings = remaining
		sb.SetItems(listingsToItems(remaining))
	}
}

func relativeTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return fmt.Sprintf("%dw ago", int(d.Hours()/(24*7)))
	}
}
