package minecraft

import (
	"context"
	"errors"
	"sort"
	"sync"

	"github.com/fredrikved/buk-gg/backend/common"
)

var (
	// ErrLinkedElsewhere means the Microsoft account is linked to another BCC person.
	ErrLinkedElsewhere = errors.New("microsoft account is linked to another user")
	// ErrTooMany means the person already has the maximum number of linked accounts.
	ErrTooMany = errors.New("too many linked microsoft accounts")
)

// Store keeps links in the person's settings and in an index keyed by XUID.
// Implementations must make Link and Unlink atomic across both.
type Store interface {
	// Link adds or refreshes link for personID. If the XUID is already linked to the
	// same person, the entry is updated (LinkedAt kept). max limits links per person.
	Link(ctx context.Context, personID string, link common.MinecraftLink, max int) (*common.Settings, error)
	// Unlink removes the XUID from personID. Unknown XUIDs are a no-op.
	Unlink(ctx context.Context, personID, xuid string) (*common.Settings, error)
	// All returns every link record (for the proxy).
	All(ctx context.Context) ([]common.MinecraftLinkRecord, error)
}

// ApplyLink is the pure update used by every Store: given the current settings and the
// current owner of the XUID ("" if none) it returns the new settings or an error.
func ApplyLink(settings *common.Settings, owner, personID string, link common.MinecraftLink, max int) (*common.Settings, error) {
	if owner != "" && owner != personID {
		return nil, ErrLinkedElsewhere
	}
	s := common.Settings{}
	if settings != nil {
		s = *settings
	}
	out := make([]*common.MinecraftLink, 0, len(s.Minecraft)+1)
	found := false
	for _, l := range s.Minecraft {
		if l == nil {
			continue
		}
		if l.XUID == link.XUID {
			n := link
			if !l.LinkedAt.IsZero() {
				n.LinkedAt = l.LinkedAt
			}
			out = append(out, &n)
			found = true
			continue
		}
		cp := *l
		out = append(out, &cp)
	}
	if !found {
		if len(out) >= max {
			return nil, ErrTooMany
		}
		n := link
		out = append(out, &n)
	}
	s.Minecraft = out
	return &s, nil
}

// ApplyUnlink returns settings without the XUID and whether it was present.
func ApplyUnlink(settings *common.Settings, xuid string) (*common.Settings, bool) {
	s := common.Settings{}
	if settings != nil {
		s = *settings
	}
	out := make([]*common.MinecraftLink, 0, len(s.Minecraft))
	removed := false
	for _, l := range s.Minecraft {
		if l == nil {
			continue
		}
		if l.XUID == xuid {
			removed = true
			continue
		}
		cp := *l
		out = append(out, &cp)
	}
	s.Minecraft = out
	return &s, removed
}

// MemoryStore is an in-memory Store for tests and local development.
type MemoryStore struct {
	mu       sync.Mutex
	Settings map[string]*common.Settings
	Index    map[string]common.MinecraftLinkRecord
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{Settings: map[string]*common.Settings{}, Index: map[string]common.MinecraftLinkRecord{}}
}

func (m *MemoryStore) Link(_ context.Context, personID string, link common.MinecraftLink, max int) (*common.Settings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	owner := m.Index[link.XUID].PersonID
	s, err := ApplyLink(m.Settings[personID], owner, personID, link, max)
	if err != nil {
		return nil, err
	}
	m.Settings[personID] = s
	for _, l := range s.Minecraft {
		if l.XUID == link.XUID {
			m.Index[link.XUID] = common.MinecraftLinkRecord{PersonID: personID, Link: *l}
		}
	}
	return s, nil
}

func (m *MemoryStore) Unlink(_ context.Context, personID, xuid string) (*common.Settings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, removed := ApplyUnlink(m.Settings[personID], xuid)
	m.Settings[personID] = s
	if removed && m.Index[xuid].PersonID == personID {
		delete(m.Index, xuid)
	}
	return s, nil
}

func (m *MemoryStore) All(_ context.Context) ([]common.MinecraftLinkRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]common.MinecraftLinkRecord, 0, len(m.Index))
	for _, r := range m.Index {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Link.XUID < out[j].Link.XUID })
	return out, nil
}
