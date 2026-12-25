package member

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/auditlog"
	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	"dragz-admin/backend/platform/httpx"
)

func service(ctx *app.Context) *Service { return NewService(ctx, ctx.DB) }

func requestTenant(r *http.Request) (uint64, bool) {
	tenantID, _ := ctxkey.TenantIDFrom(r.Context())
	return tenantID, tenantID > 0
}

func writeMemberError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, sql.ErrNoRows):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusNotFound, Code: 40401, Message: "errors.member.not_found"})
	case errors.Is(err, ErrLevelNotFound):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusNotFound, Code: 40402, Message: "errors.member.level_not_found"})
	case errors.Is(err, ErrDuplicate):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusConflict, Code: 40901, Message: "errors.member.duplicate"})
	case errors.Is(err, ErrLevelCodeExists):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusConflict, Code: 40905, Message: "errors.member.level_code_exists"})
	case errors.Is(err, ErrLevelGrowthExists):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusConflict, Code: 40906, Message: "errors.member.level_growth_exists"})
	case errors.Is(err, ErrLevelDefaultConflict):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusConflict, Code: 40907, Message: "errors.member.default_level_conflict"})
	case errors.Is(err, ErrLevelInUse):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusConflict, Code: 40902, Message: "errors.member.level_in_use"})
	case errors.Is(err, ErrInsufficientPoints):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusConflict, Code: 40903, Message: "errors.member.insufficient_points"})
	case errors.Is(err, ErrMobileTaken):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusConflict, Code: 40904, Message: "errors.member.mobile_taken"})
	case errors.Is(err, ErrEmailTaken):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusConflict, Code: 40910, Message: "errors.member.email_taken"})
	case errors.Is(err, ErrDefaultLevelMissing):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusBadRequest, Code: 40002, Message: "errors.member.default_level_missing"})
	case errors.Is(err, ErrTenantRequired):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusBadRequest, Code: 40003, Message: "errors.member.tenant_required"})
	case errors.Is(err, ErrLevelDisabled):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusBadRequest, Code: 40004, Message: "errors.member.level_disabled"})
	case errors.Is(err, ErrFieldsInvalid):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusBadRequest, Code: 40001, Message: "errors.member.fields_invalid"})
	case errors.Is(err, ErrMemberInUse):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusConflict, Code: 40908, Message: "errors.member.in_use"})
	case errors.Is(err, ErrLastLoginMethod):
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusConflict, Code: 40909, Message: "errors.member.last_login_method"})
	default:
		httpx.FailHTTP(w, r, apierrors.HTTPError{Status: http.StatusInternalServerError, Code: 50000, Message: "errors.member.failed"})
	}
}

func badMemberRequest(w http.ResponseWriter, r *http.Request) {
	httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.member.fields_invalid")
}

// ---------------------------------------------------------------------------
// Members
// ---------------------------------------------------------------------------

func listMembersHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		q := r.URL.Query()
		filter := MemberFilter{
			Keyword: q.Get("keyword"), Source: strings.TrimSpace(q.Get("source")),
			SourceChannel: strings.TrimSpace(q.Get("sourceChannel")),
			Page:          httpx.QueryInt(q.Get("page"), 1), PageSize: httpx.QueryInt(q.Get("pageSize"), 20),
		}
		if v := strings.TrimSpace(q.Get("levelId")); v != "" {
			id, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				badMemberRequest(w, r)
				return
			}
			filter.LevelID = id
		}
		if v := strings.TrimSpace(q.Get("enabled")); v == "true" || v == "false" {
			b := v == "true"
			filter.Enabled = &b
		}
		if v := strings.TrimSpace(q.Get("unboundMobile")); v == "true" || v == "false" {
			b := v == "true"
			filter.UnboundMobile = &b
		}
		for _, item := range []struct {
			key string
			dst **time.Time
		}{
			{"joinedFrom", &filter.JoinedFrom}, {"joinedTo", &filter.JoinedTo},
		} {
			if raw := strings.TrimSpace(q.Get(item.key)); raw != "" {
				parsed, err := time.Parse(time.RFC3339, raw)
				if err != nil {
					badMemberRequest(w, r)
					return
				}
				*item.dst = &parsed
			}
		}
		items, total, err := service(ctx).Repo().ListMembers(r.Context(), tenantID, filter)
		if err != nil {
			writeMemberError(w, r, err)
			return
		}
		httpx.OK(w, r, map[string]any{"items": items, "total": total, "page": filter.Page, "pageSize": filter.PageSize})
	}
}

func getMemberHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		item, err := service(ctx).Repo().GetMemberDetail(r.Context(), tenantID, id)
		if err != nil {
			writeMemberError(w, r, err)
			return
		}
		httpx.OK(w, r, item)
	}
}

type createMemberRequest struct {
	Mobile string `json:"mobile"`
	Source string `json:"source"`
	Remark string `json:"remark"`
}

func createMemberHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		var req createMemberRequest
		if !httpx.Decode(w, r, &req) {
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		item, err := service(ctx).JoinMember(r.Context(), tenantID, req.Mobile, req.Source, req.Remark, operatorID)
		if err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "create", "member.user", strconv.FormatUint(item.ID, 10), item.Mobile,
			nil, map[string]any{"mobile": item.Mobile, "source": item.Source})
		httpx.OK(w, r, item)
	}
}

type updateMemberRequest struct {
	LevelID uint64 `json:"levelId"`
	Remark  string `json:"remark"`
}

func updateMemberHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		var req updateMemberRequest
		if !httpx.Decode(w, r, &req) {
			return
		}
		repo := service(ctx).Repo()
		if req.LevelID == 0 {
			badMemberRequest(w, r)
			return
		}
		if _, err := repo.GetLevel(r.Context(), tenantID, req.LevelID); err != nil {
			writeMemberError(w, r, err)
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		if err := repo.UpdateMemberTenantLink(r.Context(), tenantID, id, req.LevelID, req.Remark, operatorID); err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "update", "member.user", strconv.FormatUint(id, 10), "",
			nil, map[string]any{"levelId": req.LevelID, "remark": req.Remark})
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

type enabledRequest struct {
	Enabled bool `json:"enabled"`
}

func setMemberEnabledHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		var req enabledRequest
		if !httpx.Decode(w, r, &req) {
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		if err := service(ctx).Repo().SetMemberTenantEnabled(r.Context(), tenantID, id, req.Enabled, operatorID); err != nil {
			writeMemberError(w, r, err)
			return
		}
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

func deleteMemberHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		if err := service(ctx).Repo().SoftDeleteMemberTenantLink(r.Context(), tenantID, id, operatorID); err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "delete", "member.user", strconv.FormatUint(id, 10), "", nil, nil)
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

type adjustMemberRequest struct {
	PointsDelta int64  `json:"pointsDelta"`
	GrowthDelta int64  `json:"growthDelta"`
	Remark      string `json:"remark"`
}

func adjustMemberHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		var req adjustMemberRequest
		if !httpx.Decode(w, r, &req) {
			return
		}
		req.Remark = strings.TrimSpace(req.Remark)
		if req.Remark == "" {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.member.adjust_remark_required")
			return
		}
		if req.PointsDelta == 0 && req.GrowthDelta == 0 {
			httpx.Fail(w, r, http.StatusBadRequest, 40001, "errors.member.adjust_delta_required")
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		res, err := service(ctx).Adjust(r.Context(), tenantID, id, req.PointsDelta, req.GrowthDelta, req.Remark, operatorID)
		if err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "adjust", "member.user", strconv.FormatUint(id, 10), "",
			nil, map[string]any{"pointsDelta": req.PointsDelta, "growthDelta": req.GrowthDelta, "remark": req.Remark})
		svc := service(ctx)
		svc.publish(r.Context(), EventPointsChanged, map[string]any{
			"tenant_id": tenantID, "member_user_id": id,
			"points_delta": req.PointsDelta, "growth_delta": req.GrowthDelta,
			"points_after": res.PointsAfter, "growth_after": res.GrowthAfter,
			"biz_type": BizAdminAdjust, "biz_no": "",
		})
		if res.LevelChanged {
			svc.publish(r.Context(), EventLevelChanged, map[string]any{
				"tenant_id": tenantID, "member_user_id": id,
				"from_level_id": res.OldLevelID, "to_level_id": res.LevelIDAfter,
				"growth": res.GrowthAfter,
			})
		}
		httpx.OK(w, r, map[string]any{"pointsAfter": res.PointsAfter, "growthAfter": res.GrowthAfter, "levelIdAfter": res.LevelIDAfter})
	}
}

func listMemberLedgerHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		q := r.URL.Query()
		items, total, err := service(ctx).Repo().ListLedger(r.Context(), tenantID, id,
			httpx.QueryInt(q.Get("page"), 1), httpx.QueryInt(q.Get("pageSize"), 20))
		if err != nil {
			writeMemberError(w, r, err)
			return
		}
		httpx.OK(w, r, map[string]any{"items": items, "total": total})
	}
}

// ---------------------------------------------------------------------------
// Levels
// ---------------------------------------------------------------------------

func listLevelsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		items, err := service(ctx).Repo().ListLevels(r.Context(), tenantID)
		if err != nil {
			writeMemberError(w, r, err)
			return
		}
		httpx.OK(w, r, map[string]any{"items": items, "total": len(items)})
	}
}

func parseLevelInput(req *saveLevelRequest) bool {
	req.Code = strings.TrimSpace(req.Code)
	req.Name = strings.TrimSpace(req.Name)
	req.DiscountRate = strings.TrimSpace(req.DiscountRate)
	req.PointsRate = strings.TrimSpace(req.PointsRate)
	if req.Code == "" || req.Name == "" || req.MinGrowth < 0 {
		return false
	}
	if req.DiscountRate == "" {
		req.DiscountRate = "100.00"
	}
	if req.PointsRate == "" {
		req.PointsRate = "1.00"
	}
	discount, err := strconv.ParseFloat(req.DiscountRate, 64)
	if err != nil || discount <= 0 || discount > 100 {
		return false
	}
	points, err := strconv.ParseFloat(req.PointsRate, 64)
	if err != nil || points < 0 {
		return false
	}
	if len(req.Benefits) == 0 {
		req.Benefits = json.RawMessage("[]")
	}
	if !json.Valid(req.Benefits) {
		return false
	}
	return true
}

type saveLevelRequest struct {
	Code         string          `json:"code"`
	Name         string          `json:"name"`
	MinGrowth    int64           `json:"minGrowth"`
	DiscountRate string          `json:"discountRate"`
	PointsRate   string          `json:"pointsRate"`
	Benefits     json.RawMessage `json:"benefits"`
	IsDefault    bool            `json:"isDefault"`
	Enabled      bool            `json:"enabled"`
	Remark       string          `json:"remark"`
}

func levelSaveInput(req saveLevelRequest) SaveLevelInput {
	return SaveLevelInput{
		Code: req.Code, Name: req.Name, MinGrowth: req.MinGrowth,
		DiscountRate: req.DiscountRate, PointsRate: req.PointsRate,
		Benefits: req.Benefits, IsDefault: req.IsDefault, Enabled: req.Enabled,
		Remark: strings.TrimSpace(req.Remark),
	}
}

func createLevelHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		var req saveLevelRequest
		if !httpx.Decode(w, r, &req) || !parseLevelInput(&req) {
			badMemberRequest(w, r)
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		id, err := service(ctx).Repo().CreateLevel(r.Context(), tenantID, levelSaveInput(req), operatorID)
		if err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "create", "member.level", strconv.FormatUint(id, 10), req.Name,
			nil, map[string]any{"code": req.Code, "minGrowth": req.MinGrowth})
		httpx.OK(w, r, map[string]uint64{"id": id})
	}
}

func updateLevelHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		var req saveLevelRequest
		if !httpx.Decode(w, r, &req) || !parseLevelInput(&req) {
			badMemberRequest(w, r)
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		if err := service(ctx).Repo().UpdateLevel(r.Context(), tenantID, id, levelSaveInput(req), operatorID); err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "update", "member.level", strconv.FormatUint(id, 10), req.Name,
			nil, map[string]any{"code": req.Code, "minGrowth": req.MinGrowth})
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

func setLevelEnabledHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		var req enabledRequest
		if !httpx.Decode(w, r, &req) {
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		if err := service(ctx).Repo().SetLevelEnabled(r.Context(), tenantID, id, req.Enabled, operatorID); err != nil {
			writeMemberError(w, r, err)
			return
		}
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

func setLevelDefaultHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		if err := service(ctx).Repo().SetLevelDefault(r.Context(), tenantID, id, operatorID); err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "update", "member.level", strconv.FormatUint(id, 10), "",
			nil, map[string]any{"isDefault": true})
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

func deleteLevelHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, ok := requestTenant(r)
		if !ok {
			badMemberRequest(w, r)
			return
		}
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		if err := service(ctx).Repo().DeleteLevel(r.Context(), tenantID, id, operatorID); err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "delete", "member.level", strconv.FormatUint(id, 10), "", nil, nil)
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

// ---------------------------------------------------------------------------
// Platform console: global member account management (member_user)
// ---------------------------------------------------------------------------

type saveAccountRequest struct {
	Nickname string `json:"nickname"`
	Mobile   string `json:"mobile"`
	Email    string `json:"email"`
	Gender   int16  `json:"gender"`
	Remark   string `json:"remark"`
	Enabled  *bool  `json:"enabled"`
}

// validAccountEmail mirrors the core user email rule (single @, dotted domain,
// no whitespace or angle brackets) so both consoles accept the same addresses.
func validAccountEmail(email string) bool {
	if email == "" {
		return true
	}
	if len(email) > 255 || strings.ContainsAny(email, " \t\r\n<>()[],:;\\\"") {
		return false
	}
	at := strings.LastIndexByte(email, '@')
	if at <= 0 || at != strings.IndexByte(email, '@') || at == len(email)-1 {
		return false
	}
	domain := email[at+1:]
	return !strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".") && strings.Contains(domain, ".")
}

func normalizeAccountRequest(req *saveAccountRequest, requireMobile bool) bool {
	req.Nickname = strings.TrimSpace(req.Nickname)
	req.Mobile = normalizeMobile(req.Mobile)
	req.Email = strings.TrimSpace(req.Email)
	req.Remark = strings.TrimSpace(req.Remark)
	if utf8.RuneCountInString(req.Nickname) > 64 || utf8.RuneCountInString(req.Remark) > 500 {
		return false
	}
	if utf8.RuneCountInString(req.Mobile) > 32 || (requireMobile && req.Mobile == "") {
		return false
	}
	if req.Gender < 0 || req.Gender > 2 {
		return false
	}
	return validAccountEmail(req.Email)
}

func listAccountsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		filter := MemberAccountFilter{
			Keyword: q.Get("keyword"),
			Page:    httpx.QueryInt(q.Get("page"), 1), PageSize: httpx.QueryInt(q.Get("pageSize"), 20),
		}
		for _, item := range []struct {
			key string
			dst **bool
		}{
			{"enabled", &filter.Enabled}, {"socialBound", &filter.SocialBound},
		} {
			raw := strings.TrimSpace(q.Get(item.key))
			if raw == "" {
				continue
			}
			if raw != "true" && raw != "false" {
				badMemberRequest(w, r)
				return
			}
			value := raw == "true"
			*item.dst = &value
		}
		filter.SocialProvider = strings.TrimSpace(q.Get("socialProvider"))
		for _, item := range []struct {
			key string
			dst **time.Time
		}{
			{"registeredFrom", &filter.RegisteredFrom}, {"registeredTo", &filter.RegisteredTo},
		} {
			if raw := strings.TrimSpace(q.Get(item.key)); raw != "" {
				parsed, err := time.Parse(time.RFC3339, raw)
				if err != nil {
					badMemberRequest(w, r)
					return
				}
				*item.dst = &parsed
			}
		}
		items, total, err := service(ctx).Repo().ListAccounts(r.Context(), filter)
		if err != nil {
			writeMemberError(w, r, err)
			return
		}
		httpx.OK(w, r, map[string]any{"items": items, "total": total, "page": filter.Page, "pageSize": filter.PageSize})
	}
}

func getAccountHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		detail, err := service(ctx).Repo().GetAccountDetail(r.Context(), id)
		if err != nil {
			writeMemberError(w, r, err)
			return
		}
		httpx.OK(w, r, detail)
	}
}

func createAccountHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveAccountRequest
		if !httpx.Decode(w, r, &req) {
			return
		}
		if !normalizeAccountRequest(&req, true) {
			badMemberRequest(w, r)
			return
		}
		enabled := true
		if req.Enabled != nil {
			enabled = *req.Enabled
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		id, err := service(ctx).Repo().CreateAccount(r.Context(), SaveMemberAccountInput{
			Nickname: req.Nickname, Mobile: req.Mobile, Email: req.Email,
			Gender: req.Gender, Remark: req.Remark, Enabled: enabled,
		}, operatorID)
		if err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "create", "member.account", strconv.FormatUint(id, 10), req.Mobile,
			nil, map[string]any{"mobile": req.Mobile, "nickname": req.Nickname, "email": req.Email})
		httpx.OK(w, r, map[string]uint64{"id": id})
	}
}

func updateAccountHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		var req saveAccountRequest
		if !httpx.Decode(w, r, &req) {
			return
		}
		if !normalizeAccountRequest(&req, false) {
			badMemberRequest(w, r)
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		if err := service(ctx).SaveAccount(r.Context(), id, UpdateMemberAccountInput{
			Nickname: req.Nickname, Mobile: req.Mobile, Email: req.Email,
			Gender: req.Gender, Remark: req.Remark, Enabled: req.Enabled,
		}, operatorID); err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "update", "member.account", strconv.FormatUint(id, 10), "",
			nil, map[string]any{"nickname": req.Nickname, "mobile": req.Mobile, "email": req.Email})
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

type accountMobileRequest struct {
	Mobile string `json:"mobile"`
}

func updateAccountMobileHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		var req accountMobileRequest
		if !httpx.Decode(w, r, &req) {
			return
		}
		mobile := normalizeMobile(req.Mobile)
		if mobile == "" || utf8.RuneCountInString(mobile) > 32 {
			badMemberRequest(w, r)
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		if err := service(ctx).BindMemberMobile(r.Context(), id, mobile, operatorID); err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "update", "member.account", strconv.FormatUint(id, 10), "",
			nil, map[string]any{"mobile": mobile})
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

func setAccountEnabledHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		var req enabledRequest
		if !httpx.Decode(w, r, &req) {
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		if err := service(ctx).Repo().SetAccountEnabled(r.Context(), id, req.Enabled, operatorID); err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "update", "member.account", strconv.FormatUint(id, 10), "",
			nil, map[string]any{"enabled": req.Enabled})
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

func deleteAccountHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		operatorID, _ := httpx.CurrentUserID(r.Context())
		if err := service(ctx).Repo().DeleteAccount(r.Context(), id, operatorID); err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "delete", "member.account", strconv.FormatUint(id, 10), "", nil, nil)
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}

func unbindAccountSocialHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := httpx.PathID(r)
		if !valid {
			badMemberRequest(w, r)
			return
		}
		bindingID, err := strconv.ParseUint(pathvar.Vars(r)["bindingId"], 10, 64)
		if err != nil || bindingID == 0 {
			badMemberRequest(w, r)
			return
		}
		identity, err := service(ctx).Repo().UnbindAccountIdentity(r.Context(), id, bindingID)
		if err != nil {
			writeMemberError(w, r, err)
			return
		}
		auditlog.AnnotateChange(r, "unbind_oauth", "member.account", strconv.FormatUint(id, 10), "",
			nil, map[string]any{
				"bindingId": bindingID, "providerId": identity.ProviderID,
				"externalUserId": identity.ExternalUserID,
			})
		httpx.OK(w, r, map[string]bool{"success": true})
	}
}
