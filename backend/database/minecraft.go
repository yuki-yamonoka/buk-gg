package database

import (
	"context"

	"cloud.google.com/go/firestore"
	status "github.com/ansel1/merry/v2/grpcstatus"
	"github.com/fredrikved/buk-gg/backend/common"
	"github.com/fredrikved/buk-gg/backend/minecraft"
	"google.golang.org/grpc/codes"
)

const (
	settingsCollection       = "settings"
	minecraftLinksCollection = "minecraftLinks"
)

// MinecraftStore implements minecraft.Store on Firestore: the link is kept in
// settings/<personId>.Minecraft and in the index minecraftLinks/<xuid>, both written in one
// transaction so a Microsoft account can only ever belong to one person.
type MinecraftStore struct {
	client *firestore.Client
}

var _ minecraft.Store = (*MinecraftStore)(nil)

// Minecraft returns the Firestore-backed link store.
func (s *Store) Minecraft() *MinecraftStore {
	return &MinecraftStore{client: s.client}
}

func txGet[T any](tx *firestore.Transaction, ref *firestore.DocumentRef) (*T, error) {
	doc, err := tx.Get(ref)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return nil, nil
		}
		return nil, err
	}
	var v T
	if err := doc.DataTo(&v); err != nil {
		return nil, err
	}
	return &v, nil
}

func (m *MinecraftStore) Link(ctx context.Context, personID string, link common.MinecraftLink, max int) (*common.Settings, error) {
	settingsRef := m.client.Collection(settingsCollection).Doc(personID)
	indexRef := m.client.Collection(minecraftLinksCollection).Doc(link.XUID)
	var result *common.Settings
	err := m.client.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		settings, err := txGet[common.Settings](tx, settingsRef)
		if err != nil {
			return err
		}
		rec, err := txGet[common.MinecraftLinkRecord](tx, indexRef)
		if err != nil {
			return err
		}
		owner := ""
		if rec != nil {
			owner = rec.PersonID
		}
		updated, err := minecraft.ApplyLink(settings, owner, personID, link, max)
		if err != nil {
			return err
		}
		var stored common.MinecraftLink
		for _, l := range updated.Minecraft {
			if l.XUID == link.XUID {
				stored = *l
			}
		}
		if err := tx.Set(settingsRef, *updated); err != nil {
			return err
		}
		if err := tx.Set(indexRef, common.MinecraftLinkRecord{PersonID: personID, Link: stored}); err != nil {
			return err
		}
		result = updated
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (m *MinecraftStore) Unlink(ctx context.Context, personID, xuid string) (*common.Settings, error) {
	settingsRef := m.client.Collection(settingsCollection).Doc(personID)
	indexRef := m.client.Collection(minecraftLinksCollection).Doc(xuid)
	var result *common.Settings
	err := m.client.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		settings, err := txGet[common.Settings](tx, settingsRef)
		if err != nil {
			return err
		}
		rec, err := txGet[common.MinecraftLinkRecord](tx, indexRef)
		if err != nil {
			return err
		}
		updated, removed := minecraft.ApplyUnlink(settings, xuid)
		result = updated
		if !removed {
			return nil
		}
		if err := tx.Set(settingsRef, *updated); err != nil {
			return err
		}
		if rec != nil && rec.PersonID == personID {
			return tx.Delete(indexRef)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (m *MinecraftStore) All(ctx context.Context) ([]common.MinecraftLinkRecord, error) {
	docs, err := m.client.Collection(minecraftLinksCollection).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	out := make([]common.MinecraftLinkRecord, 0, len(docs))
	for _, d := range docs {
		var r common.MinecraftLinkRecord
		if err := d.DataTo(&r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}
