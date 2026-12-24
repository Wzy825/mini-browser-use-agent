// profile.go 本期只做改名与软删；创建/认证/检查在 W3。
// 规则全在这里，存储交给 ProfileStore，于是这层可以纯单测。
package browser

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Profile 是可跨浏览器复用的登录态。存储 key 永远用 ProfileID，不用 Name。
type Profile struct {
	ProfileID  string   `json:"profile_id"`
	Name       string   `json:"name"` // 只是标签：改名不能动存储路径
	ProjectID  string   `json:"project_id"`
	Sites      []string `json:"sites,omitempty"`
	Status     string   `json:"status"` // valid|expired|unknown
	CreatedAt  string   `json:"created_at"`
	UpdatedAt  string   `json:"updated_at"`
	LastUsedAt string   `json:"last_used_at,omitempty"`
	DeletedAt  string   `json:"deleted_at,omitempty"`
}

const (
	ProfileNameMin        = 1
	ProfileNameMax        = 40
	ProfileSoftDeleteDays = 7 // 方案 4.9：软删后可恢复
)

// ProfileStore 由存储层实现。不存在时返回 CodeError(ErrProfileNotFound)。
type ProfileStore interface {
	Get(projectID, profileID string) (Profile, error) // 已软删的也要能读到（DeletedAt 非空）
	Rename(projectID, profileID, name string, now time.Time) (Profile, error)
	SoftDelete(projectID, profileID string, now time.Time) (Profile, error)
	// InUse 由会话管理器回答：有没有会话正拿着这个 profile。
	InUse(profileID string) bool
}

// ── 改名 ────────────────────────────────────────────────

type RenameProfileReq struct {
	Name string `json:"name"`
}

// RenameProfileResp 四个字段，renamed 不是装饰：改成同名也要 true，否则前端不知道该不该刷。
type RenameProfileResp struct {
	ProfileID string `json:"profile_id"`
	Name      string `json:"name"`
	UpdatedAt string `json:"updated_at"`
	Renamed   bool   `json:"renamed"`
}

// ValidateProfileName：首尾空格直接拒，不静默 trim —— 静默 trim 会让"改名后再按名查"查不到。
func ValidateProfileName(raw string) (string, error) {
	if raw != strings.TrimSpace(raw) {
		return "", NewCodeError(ErrProfileNameInvalid, "名称首尾不能有空格")
	}
	if utf8.RuneCountInString(raw) < ProfileNameMin {
		return "", NewCodeError(ErrProfileNameInvalid, "名称不能为空")
	}
	if utf8.RuneCountInString(raw) > ProfileNameMax {
		return "", NewCodeError(ErrProfileNameInvalid, fmt.Sprintf("名称最多 %d 个字符", ProfileNameMax))
	}
	for _, r := range raw {
		if unicode.IsControl(r) {
			return "", NewCodeError(ErrProfileNameInvalid, "名称不能含控制字符")
		}
	}
	return raw, nil
}

func RenameProfile(st ProfileStore, projectID, profileID string, req RenameProfileReq, now time.Time) (RenameProfileResp, error) {
	name, err := ValidateProfileName(req.Name)
	if err != nil {
		return RenameProfileResp{}, err
	}
	p, err := st.Get(projectID, profileID)
	if err != nil {
		return RenameProfileResp{}, err
	}
	if p.DeletedAt != "" { // 已删的当不存在，不许"改名复活"
		return RenameProfileResp{}, NewCodeError(ErrProfileNotFound, "该 Profile 已删除")
	}
	if p.Name == name { // 幂等：不写库、不动 updated_at
		return RenameProfileResp{ProfileID: p.ProfileID, Name: p.Name, UpdatedAt: p.UpdatedAt, Renamed: true}, nil
	}
	np, err := st.Rename(projectID, profileID, name, now)
	if err != nil {
		return RenameProfileResp{}, err
	}
	return RenameProfileResp{ProfileID: np.ProfileID, Name: np.Name, UpdatedAt: np.UpdatedAt, Renamed: true}, nil
}

// ── 软删 ────────────────────────────────────────────────

// DeleteProfileResp 四个字段：deleted 幂等、restorable_until 是可恢复窗口。
type DeleteProfileResp struct {
	ProfileID       string `json:"profile_id"`
	Deleted         bool   `json:"deleted"`
	DeletedAt       string `json:"deleted_at"`
	RestorableUntil string `json:"restorable_until"`
}

func DeleteProfile(st ProfileStore, projectID, profileID string, now time.Time) (DeleteProfileResp, error) {
	p, err := st.Get(projectID, profileID)
	if err != nil {
		return DeleteProfileResp{}, err
	}
	if p.DeletedAt != "" { // 幂等：重复删不延长可恢复窗口
		return DeleteProfileResp{ProfileID: p.ProfileID, Deleted: true,
			DeletedAt: p.DeletedAt, RestorableUntil: restorableUntil(p.DeletedAt)}, nil
	}
	if st.InUse(profileID) { // 删掉正在跑的登录态是最难查的故障
		return DeleteProfileResp{}, NewCodeError(ErrProfileInUse, "会话正在使用该 Profile,先停会话再删除")
	}
	np, err := st.SoftDelete(projectID, profileID, now)
	if err != nil {
		return DeleteProfileResp{}, err
	}
	return DeleteProfileResp{ProfileID: np.ProfileID, Deleted: true,
		DeletedAt: np.DeletedAt, RestorableUntil: restorableUntil(np.DeletedAt)}, nil
}

func restorableUntil(deletedAt string) string {
	t, err := time.Parse(time.RFC3339, deletedAt)
	if err != nil {
		return ""
	}
	return t.Add(ProfileSoftDeleteDays * 24 * time.Hour).UTC().Format(time.RFC3339)
}

// ResolveProfileByName 按名解析成 id：命中多条必须报歧义，不许取第一条。
// 对应参考源码 browser.py:336（名称精确匹配，多条要求传 id）。
func ResolveProfileByName(cands []Profile, name string) (string, error) {
	var hit []Profile
	for _, p := range cands {
		if p.DeletedAt == "" && p.Name == name {
			hit = append(hit, p)
		}
	}
	switch len(hit) {
	case 0:
		return "", NewCodeError(ErrProfileNotFound, fmt.Sprintf("没有名为 %q 的 Profile", name))
	case 1:
		return hit[0].ProfileID, nil
	default:
		return "", NewCodeError(ErrProfileAmbiguous,
			fmt.Sprintf("名为 %q 的 Profile 有 %d 个，请直接传 profile_id", name, len(hit)))
	}
}

// Profile 列表响应（接口用）
type ListProfilesResp struct {
	Profiles []Profile `json:"profiles"`
}

// 创建 Profile 请求
type CreateProfileReq struct {
	Name string `json:"name"`
}
