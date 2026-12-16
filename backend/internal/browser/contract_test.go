// contract_test.go 拦"加了字段没人红"。只测本包已定义的类型，不依赖 CDP。
package browser

import (
	"testing"
	"time"
)

// ── 假 store：只为能跑 DeleteProfile / RenameProfile ──────────

type fakeProfiles struct {
	byID  map[string]*Profile
	inUse bool
}

func newFakeProfiles(ps ...Profile) *fakeProfiles {
	f := &fakeProfiles{byID: map[string]*Profile{}}
	for i := range ps {
		p := ps[i]
		f.byID[p.ProfileID] = &p
	}
	return f
}

func (f *fakeProfiles) Get(projectID, profileID string) (Profile, error) {
	p, ok := f.byID[profileID]
	if !ok {
		return Profile{}, NewCodeError(ErrProfileNotFound, "not found")
	}
	return *p, nil
}

func (f *fakeProfiles) Rename(projectID, profileID, name string, now time.Time) (Profile, error) {
	p, ok := f.byID[profileID]
	if !ok {
		return Profile{}, NewCodeError(ErrProfileNotFound, "not found")
	}
	p.Name = name
	p.UpdatedAt = now.UTC().Format(time.RFC3339)
	return *p, nil
}

func (f *fakeProfiles) SoftDelete(projectID, profileID string, now time.Time) (Profile, error) {
	p, ok := f.byID[profileID]
	if !ok {
		return Profile{}, NewCodeError(ErrProfileNotFound, "not found")
	}
	p.DeletedAt = now.UTC().Format(time.RFC3339)
	return *p, nil
}

func (f *fakeProfiles) InUse(profileID string) bool { return f.inUse }

// ── tab ────────────────────────────────────────────────

func TestDiffTabs(t *testing.T) {
	prev := []Tab{{TabID: "t1"}, {TabID: "t2"}}
	cur := []Tab{{TabID: "t1"}, {TabID: "t3"}}
	opened, closed := DiffTabs(prev, cur)
	if len(opened) != 1 || opened[0].TabID != "t3" {
		t.Fatalf("opened 不对：%+v", opened)
	}
	if len(closed) != 1 || closed[0] != "t2" {
		t.Fatalf("closed 不对：%+v", closed)
	}
}

func TestTabSwitchChange(t *testing.T) {
	a := PageRef{URL: "https://a"}
	cases := []struct {
		from, to string
		p1, p2   PageRef
		want     string
	}{
		{"t1", "t1", a, a, ChangeNoChange},
		{"t1", "t2", a, PageRef{URL: "https://b"}, ChangeNavigated},
		{"t1", "t2", a, a, ChangeChanged},
	}
	for _, c := range cases {
		if got := TabSwitchChange(c.from, c.to, c.p1, c.p2); got != c.want {
			t.Fatalf("%s→%s 应为 %s,得 %s", c.from, c.to, c.want, got)
		}
	}
}

func TestTabStateResolveUnknown(t *testing.T) {
	s := newTabState()
	if _, err := s.Upsert("target-a", "https://a", "A", "", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve(""); err != nil {
		t.Fatalf("空 tab_id 应回落到 active:%v", err)
	}
	_, err := s.Resolve("t9")
	if err == nil {
		t.Fatal("未知 tab 必须报错")
	}
	ce, ok := err.(*CodeError)
	if !ok || ce.Code != ErrTabNotFound {
		t.Fatalf("应回 tab_not_found,得 %v", err)
	}
}

func TestTabLimit(t *testing.T) {
	s := newTabState()
	for i := 0; i < TabLimit; i++ {
		if _, err := s.Upsert(string(rune('a'+i)), "u", "t", "", false, time.Now()); err != nil {
			t.Fatalf("第 %d 个不该失败：%v", i+1, err)
		}
	}
	if _, err := s.Upsert("overflow", "u", "t", "", false, time.Now()); err == nil {
		t.Fatal("超过 TabLimit 必须报错")
	}
}

// ── Profile ────────────────────────────────────────────

func TestProfileNameValidation(t *testing.T) {
	for _, bad := range []string{"", " 空格 ", "\x7f"} {
		if _, err := ValidateProfileName(bad); err == nil {
			t.Fatalf("%q 应被拒", bad)
		}
	}
	if n, err := ValidateProfileName("美区-主号"); err != nil || n != "美区-主号" {
		t.Fatalf("正常名不该被拒：%v", err)
	}
}

func TestResolveProfileByNameAmbiguous(t *testing.T) {
	cands := []Profile{{ProfileID: "p1", Name: "主号"}, {ProfileID: "p2", Name: "主号"}}
	if _, err := ResolveProfileByName(cands, "主号"); err == nil {
		t.Fatal("同名两条必须报 profile_ambiguous")
	}
	if id, err := ResolveProfileByName([]Profile{{ProfileID: "p1", Name: "主号"}}, "主号"); err != nil || id != "p1" {
		t.Fatalf("唯一命中应返回 p1:%v", err)
	}
}

func TestDeleteProfileIdempotent(t *testing.T) {
	st := newFakeProfiles(Profile{ProfileID: "p1", Name: "主号"})
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	a, err := DeleteProfile(st, "proj", "p1", now)
	if err != nil {
		t.Fatal(err)
	}
	b, err := DeleteProfile(st, "proj", "p1", now.Add(48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !a.Deleted || !b.Deleted || a.DeletedAt != b.DeletedAt || a.RestorableUntil != b.RestorableUntil {
		t.Fatalf("重复删必须幂等且不延长窗口：%+v / %+v", a, b)
	}
}

func TestRenameProfileAfterDelete(t *testing.T) {
	st := newFakeProfiles(Profile{ProfileID: "p1", Name: "旧名", DeletedAt: "2026-12-01T00:00:00Z"})
	if _, err := RenameProfile(st, "proj", "p1", RenameProfileReq{Name: "新名"}, time.Now()); err == nil {
		t.Fatal("已删除的 Profile 不许改名复活")
	}
}
