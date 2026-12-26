package store_test

import (
	"context"
	"path/filepath"
	"testing"

	"kernpad/internal/db"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

func openStatsStore(t *testing.T) *store.Store {
	t.Helper()
	d, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "stats.db"), "")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return store.New(d)
}

func TestRecordViewCountsViewsUniquesAndRefs(t *testing.T) {
	ctx := context.Background()
	st := openStatsStore(t)

	for i := 0; i < 3; i++ {
		if err := st.RecordView(ctx, "site", "visitor-a", "example.com"); err != nil {
			t.Fatalf("record view: %v", err)
		}
	}
	if err := st.RecordView(ctx, "site", "visitor-b", ""); err != nil {
		t.Fatalf("record view: %v", err)
	}

	ov, err := st.StatsOverview(ctx, 7)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if ov.Views != 4 {
		t.Fatalf("views = %d, want 4", ov.Views)
	}
	if ov.Uniques != 2 {
		t.Fatalf("uniques = %d, want 2", ov.Uniques)
	}
	if ov.Today != 4 {
		t.Fatalf("today = %d, want 4", ov.Today)
	}
	if len(ov.Series) != 7 {
		t.Fatalf("series = %d, want 7", len(ov.Series))
	}
	if len(ov.Refs) != 1 || ov.Refs[0].Host != "example.com" || ov.Refs[0].Views != 3 {
		t.Fatalf("refs = %+v", ov.Refs)
	}
}

func TestContentViewAlsoCountsSite(t *testing.T) {
	ctx := context.Background()
	st := openStatsStore(t)
	if err := st.RecordView(ctx, "01CONTENT", "visitor-a", ""); err != nil {
		t.Fatalf("record: %v", err)
	}
	ov, err := st.StatsOverview(ctx, 7)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if ov.Views != 1 {
		t.Fatalf("site views = %d, want 1", ov.Views)
	}
	if len(ov.Top) != 1 || ov.Top[0].ID != "01CONTENT" || ov.Top[0].Views != 1 {
		t.Fatalf("top = %+v", ov.Top)
	}
}

func TestMediaFolderMoveAndList(t *testing.T) {
	ctx := context.Background()
	st := openStatsStore(t)

	m := &model.Media{Name: "a.png", Path: "2026/12/a.png", Mime: "image/png", Size: 10, SHA256: "x"}
	if err := st.CreateMedia(ctx, m); err != nil {
		t.Fatalf("create media: %v", err)
	}
	if err := st.SetMediaFolder(ctx, m.ID, "旅行"); err != nil {
		t.Fatalf("set folder: %v", err)
	}
	folders, err := st.MediaFolders(ctx)
	if err != nil {
		t.Fatalf("folders: %v", err)
	}
	if len(folders) != 1 || folders[0].Name != "旅行" || folders[0].Count != 1 {
		t.Fatalf("folders = %+v", folders)
	}
	items, total, err := st.ListMediaIn(ctx, "", "", "旅行", false, 1, 10)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("list in folder: total=%d items=%d err=%v", total, len(items), err)
	}
	items, total, err = st.ListMediaIn(ctx, "", "", "不存在", false, 1, 10)
	if err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("list other folder: total=%d items=%d err=%v", total, len(items), err)
	}
	if err := st.SetMediaFolder(ctx, m.ID, ""); err != nil {
		t.Fatalf("move back: %v", err)
	}
	folders, _ = st.MediaFolders(ctx)
	if len(folders) != 0 {
		t.Fatalf("folders after move = %+v", folders)
	}
}
