package admin

import (
	"context"
	"errors"
	"testing"
)

type fakeStore struct {
	users    map[int64]*UserSummary
	channels []ChannelSummary
	settings map[string]string
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		users: map[int64]*UserSummary{
			1: {ID: 1, FirstName: "Admin", IsAdmin: true},
			2: {ID: 2, FirstName: "Comum"},
		},
		channels: []ChannelSummary{{ID: -100, Title: "Canal", OwnerID: 1}},
		settings: map[string]string{},
	}
}

func (f *fakeStore) ListUsers(context.Context, int, int) ([]UserSummary, error) {
	var out []UserSummary
	for _, u := range f.users {
		out = append(out, *u)
	}
	return out, nil
}

func (f *fakeStore) CountUsers(context.Context) (int64, error) { return int64(len(f.users)), nil }

func (f *fakeStore) GetUser(_ context.Context, id int64) (*UserSummary, error) {
	return f.users[id], nil
}

func (f *fakeStore) ListChannels(context.Context, int, int) ([]ChannelSummary, error) {
	return f.channels, nil
}

func (f *fakeStore) CountChannels(context.Context) (int64, error) { return int64(len(f.channels)), nil }

func (f *fakeStore) ListSettings(context.Context) ([]Setting, error) { return nil, nil }

func (f *fakeStore) UpsertSetting(_ context.Context, key, value string) error {
	f.settings[key] = value
	return nil
}

func (f *fakeStore) DeleteSetting(_ context.Context, key string) (bool, error) {
	_, ok := f.settings[key]
	delete(f.settings, key)
	return ok, nil
}

func TestIsAdmin(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store, 99)

	if !svc.IsAdmin(ctx, 99) {
		t.Error("owner deveria ser admin")
	}
	if !svc.IsAdmin(ctx, 1) {
		t.Error("flag admin deveria valer")
	}
	if svc.IsAdmin(ctx, 2) {
		t.Error("usuário comum não é admin")
	}
	if svc.IsAdmin(ctx, 123456) {
		t.Error("usuário inexistente não é admin")
	}
}

func TestLists(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newFakeStore(), 0)

	users, total, err := svc.ListUsers(ctx, Page{Limit: -5, Offset: -1})
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 2 || total != 2 {
		t.Errorf("users = %d, total = %d", len(users), total)
	}

	channels, total, err := svc.ListChannels(ctx, Page{Limit: 500})
	if err != nil || len(channels) != 1 || total != 1 {
		t.Errorf("channels = %d, total = %d, err = %v", len(channels), total, err)
	}
}

func TestSettings(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store, 0)

	if err := svc.SetSetting(ctx, " ", "{}"); !errors.Is(err, ErrKeyRequired) {
		t.Errorf("esperava ErrKeyRequired, obteve %v", err)
	}
	if err := svc.SetSetting(ctx, "maintenance", "{invalido"); !errors.Is(err, ErrInvalidValue) {
		t.Errorf("esperava ErrInvalidValue, obteve %v", err)
	}
	if err := svc.SetSetting(ctx, "maintenance", `{"enabled":true}`); err != nil {
		t.Fatal(err)
	}
	if store.settings["maintenance"] != `{"enabled":true}` {
		t.Errorf("settings = %v", store.settings)
	}

	if err := svc.DeleteSetting(ctx, "maintenance"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteSetting(ctx, "maintenance"); !errors.Is(err, ErrSettingNotFound) {
		t.Errorf("esperava ErrSettingNotFound, obteve %v", err)
	}
}

func TestPageNormalize(t *testing.T) {
	if p := (Page{}).Normalize(); p.Limit != DefaultLimit || p.Offset != 0 {
		t.Errorf("p = %+v", p)
	}
	if p := (Page{Limit: 999}).Normalize(); p.Limit != MaxLimit {
		t.Errorf("p = %+v", p)
	}
	if p := (Page{Limit: 10, Offset: -3}).Normalize(); p.Offset != 0 {
		t.Errorf("p = %+v", p)
	}
}
