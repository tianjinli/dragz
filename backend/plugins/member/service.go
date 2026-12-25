package member

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/store"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
	"dragz-admin/backend/platform/eventbus"
)

const (
	EventUserCreated   = "member.user_created"
	EventTenantJoined  = "member.tenant_joined"
	EventLevelChanged  = "member.level_changed"
	EventPointsChanged = "member.points_changed"
	EventOrderPaid     = "mall.order.paid"
	EventOrderRefunded = "mall.order.refunded"
)

const (
	SourceManual   = "manual"
	SourceImport   = "import"
	SourceRegister = "register"
	SourceOrder    = "order"

	BizRegisterGift = "register_gift"
	BizOrderEarn    = "order_earn"
	BizOrderRedeem  = "order_redeem"
	BizOrderRefund  = "order_refund"
	BizAdminAdjust  = "admin_adjust"
	BizExpire       = "expire"

	SettingPointsPerYuan = "member.pointsPerYuan"
	SettingGrowthPerYuan = "member.growthPerYuan"
)

type Service struct {
	repo *Repository
	app  *app.Context
}

func NewService(appCtx *app.Context, db *store.DB) *Service {
	return &Service{repo: NewRepository(appCtx, db), app: appCtx}
}

func (s *Service) Repo() *Repository { return s.repo }

// ApplyValueInput is the single write path for points and growth changes.
type ApplyValueInput struct {
	TenantID     uint64
	MemberUserID uint64
	BizType      string
	BizNo        string
	PointsDelta  int64
	GrowthDelta  int64
	Remark       string
	OperatorID   uint64
}

type ApplyValueResult struct {
	Idempotent   bool
	PointsAfter  int64
	GrowthAfter  int64
	LevelIDAfter uint64
	LevelChanged bool
	OldLevelID   uint64
}

// addInt64 adds two balances without wrapping on overflow.
func addInt64(a, b int64) (int64, bool) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, false
	}
	return a + b, true
}

// ApplyValue locks the membership row, enforces idempotency on biz_no, computes
// the new balance and level, updates the row and appends one ledger entry. It
// must run inside a tenant transaction (request hook or platformTx).
func (s *Service) ApplyValue(ctx context.Context, q *sqlcstore.Queries, in ApplyValueInput) (ApplyValueResult, error) {
	if in.TenantID == 0 || in.MemberUserID == 0 {
		return ApplyValueResult{}, ErrTenantRequired
	}
	link, err := q.GetMemberTenantLinkForUpdate(ctx, sqlcstore.GetMemberTenantLinkForUpdateParams{
		TenantID: in.TenantID, MemberUserID: in.MemberUserID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ApplyValueResult{}, ErrNotFound
	}
	if err != nil {
		return ApplyValueResult{}, mapMemberErr(err)
	}
	if in.BizNo != "" {
		_, err := q.GetMemberLedgerByBiz(ctx, sqlcstore.GetMemberLedgerByBizParams{
			TenantID: in.TenantID, BizType: in.BizType, BizNo: in.BizNo,
		})
		if err == nil {
			return ApplyValueResult{
				Idempotent: true, PointsAfter: link.Points, GrowthAfter: link.Growth,
				LevelIDAfter: link.LevelID, OldLevelID: link.LevelID,
			}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return ApplyValueResult{}, mapMemberErr(err)
		}
	}

	newPoints, ok := addInt64(link.Points, in.PointsDelta)
	if !ok {
		return ApplyValueResult{}, errors.New("member: balance overflow")
	}
	if newPoints < 0 {
		return ApplyValueResult{}, ErrInsufficientPoints
	}
	newGrowth, ok := addInt64(link.Growth, in.GrowthDelta)
	if !ok {
		return ApplyValueResult{}, errors.New("member: balance overflow")
	}
	if newGrowth < 0 {
		newGrowth = 0
	}

	levelID := link.LevelID
	qualified, err := q.GetHighestQualifiedMemberLevel(ctx, sqlcstore.GetHighestQualifiedMemberLevelParams{
		TenantID: in.TenantID, MinGrowth: newGrowth,
	})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ApplyValueResult{}, mapMemberErr(err)
	}
	if err == nil && qualified > 0 {
		levelID = uint64(qualified)
	}

	if err := q.UpdateMemberBalances(ctx, sqlcstore.UpdateMemberBalancesParams{
		TenantID: in.TenantID, MemberUserID: in.MemberUserID,
		Points: newPoints, Growth: newGrowth, LevelID: levelID,
	}); err != nil {
		return ApplyValueResult{}, mapMemberErr(err)
	}
	var levelAfter sql.NullInt64
	if levelID != 0 {
		levelAfter = sql.NullInt64{Int64: int64(levelID), Valid: true}
	}
	if err := q.InsertMemberLedger(ctx, sqlcstore.InsertMemberLedgerParams{
		TenantID: in.TenantID, MemberUserID: in.MemberUserID,
		BizType: in.BizType, BizNo: in.BizNo,
		PointsDelta: in.PointsDelta, GrowthDelta: in.GrowthDelta,
		PointsAfter: newPoints, GrowthAfter: newGrowth,
		LevelIDAfter: levelAfter, Remark: in.Remark, OperatorID: in.OperatorID,
	}); err != nil {
		return ApplyValueResult{}, mapMemberErr(err)
	}
	return ApplyValueResult{
		PointsAfter: newPoints, GrowthAfter: newGrowth,
		LevelIDAfter: levelID, LevelChanged: levelID != link.LevelID, OldLevelID: link.LevelID,
	}, nil
}

// Adjust applies a manual admin adjustment in the request transaction.
func (s *Service) Adjust(ctx context.Context, tenantID, memberUserID uint64, pointsDelta, growthDelta int64, remark string, operatorID uint64) (ApplyValueResult, error) {
	q := store.Queries(ctx, s.app.DB)
	return s.ApplyValue(ctx, q, ApplyValueInput{
		TenantID: tenantID, MemberUserID: memberUserID,
		BizType: BizAdminAdjust, BizNo: "",
		PointsDelta: pointsDelta, GrowthDelta: growthDelta,
		Remark: remark, OperatorID: operatorID,
	})
}

// JoinMember adds a member by mobile to one tenant. A new global account only
// stores the mobile (never global profile fields); an existing global account
// is reused, and a soft-deleted tenant link is revived with its assets kept.
func (s *Service) JoinMember(ctx context.Context, tenantID uint64, mobile, source, remark string, operatorID uint64) (MemberItem, error) {
	mobile = normalizeMobile(mobile)
	if mobile == "" || tenantID == 0 {
		return MemberItem{}, errors.New("member: mobile and tenant are required")
	}
	if source == "" {
		source = SourceManual
	}
	if source != SourceManual && source != SourceImport && source != SourceRegister && source != SourceOrder {
		return MemberItem{}, ErrFieldsInvalid
	}
	q := store.Queries(ctx, s.app.DB)
	user, err := q.GetMemberUserByMobile(ctx, mobile)
	created := false
	if errors.Is(err, sql.ErrNoRows) {
		id, createErr := q.CreateMemberUser(ctx, sqlcstore.CreateMemberUserParams{Mobile: mobile})
		if errors.Is(createErr, ErrMobileTaken) {
			user, err = q.GetMemberUserByMobile(ctx, mobile)
		} else if createErr != nil {
			return MemberItem{}, createErr
		} else {
			created = true
			user = sqlcstore.MemberUser{ID: int64(id), Mobile: mobile, Enabled: true}
			err = nil
		}
	}
	if err != nil {
		return MemberItem{}, mapMemberErr(err)
	}
	memberUserID := uint64(user.ID)
	defaultLevel, err := q.GetDefaultMemberLevel(ctx, tenantID)
	if errors.Is(err, sql.ErrNoRows) {
		return MemberItem{}, ErrDefaultLevelMissing
	}
	if err != nil {
		return MemberItem{}, mapMemberErr(err)
	}
	link, err := q.GetMemberTenantLink(ctx, sqlcstore.GetMemberTenantLinkParams{
		TenantID: tenantID, MemberUserID: memberUserID,
	})
	if err == nil {
		if !link.DeletedAt.Valid {
			return MemberItem{}, ErrDuplicate
		}
		// Revive the same row: keep points/growth, recompute level from current
		// enabled levels, refresh joined_at and source.
		levelID := uint64(defaultLevel.ID)
		if qualified, qErr := q.GetHighestQualifiedMemberLevel(ctx,
			sqlcstore.GetHighestQualifiedMemberLevelParams{TenantID: tenantID, MinGrowth: link.Growth}); qErr == nil && qualified > 0 {
			levelID = uint64(qualified)
		}
		affected, err := q.ReviveMemberTenantLink(ctx, sqlcstore.ReviveMemberTenantLinkParams{
			TenantID: tenantID, MemberUserID: memberUserID, LevelID: levelID,
			Source: source, UpdatedBy: operatorID,
		})
		if err != nil {
			return MemberItem{}, mapMemberErr(err)
		}
		if affected == 0 {
			return MemberItem{}, ErrNotFound
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		affected, err := q.InsertMemberTenantLink(ctx, sqlcstore.InsertMemberTenantLinkParams{
			TenantID: tenantID, MemberUserID: memberUserID, LevelID: uint64(defaultLevel.ID),
			Source: source, Remark: remark, CreatedBy: operatorID,
		})
		if err != nil {
			return MemberItem{}, mapMemberErr(err)
		}
		if affected == 0 {
			// A concurrent join won the primary-key race; treat as duplicate.
			return MemberItem{}, ErrDuplicate
		}
	} else {
		return MemberItem{}, mapMemberErr(err)
	}

	s.publish(ctx, EventTenantJoined, map[string]any{
		"tenant_id": tenantID, "member_user_id": memberUserID, "source": source,
	})
	if created {
		s.publish(ctx, EventUserCreated, map[string]any{
			"tenant_id": tenantID, "member_user_id": memberUserID,
		})
	}
	return s.repo.GetMemberDetail(ctx, tenantID, memberUserID)
}

// BindMemberMobile attaches a mobile to an existing global member account. A
// mobile already held by a different account is refused: automatic merge would
// silently move cross-tenant assets.
func (s *Service) BindMemberMobile(ctx context.Context, memberUserID uint64, mobile string, operatorID uint64) error {
	mobile = normalizeMobile(mobile)
	if mobile == "" {
		return errors.New("member: mobile is required")
	}
	q := store.Queries(ctx, s.app.DB)
	existing, err := q.GetMemberUserByMobile(ctx, mobile)
	if err == nil && existing.ID != int64(memberUserID) {
		return ErrMobileTaken
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return mapMemberErr(err)
	}
	return s.repo.UpdateMemberUserMobile(ctx, memberUserID, mobile, operatorID)
}

// ResolveSocialIdentity locates an existing member_user for a third-party login
// using (provider_id, external_user_id) first, then union_id within the same
// provider_type. It is the entry point for P2 login adapters.
func (s *Service) ResolveSocialIdentity(ctx context.Context, providerID uint64, providerType, externalUserID, unionID string) (uint64, bool, error) {
	if externalUserID != "" {
		if id, ok, err := s.repo.FindMemberIdentityByExternal(ctx, providerID, externalUserID); err != nil || ok {
			return id, ok, err
		}
	}
	if unionID != "" && providerType != "" {
		return s.repo.FindMemberIdentityByUnion(ctx, providerType, unionID)
	}
	return 0, false, nil
}

// RegisterSocialIdentity creates a global member account (mobile=” unless
// already supplied) and its member-type social binding in one transaction.
func (s *Service) RegisterSocialIdentity(ctx context.Context, tenantID uint64, profile MemberSocialProfile) (uint64, error) {
	if tenantID == 0 || profile.ProviderID == 0 || profile.ExternalUserID == "" {
		return 0, errors.New("member: invalid social profile")
	}
	q := store.Queries(ctx, s.app.DB)
	id, err := q.CreateMemberUser(ctx, sqlcstore.CreateMemberUserParams{
		Mobile: "", Nickname: profile.ExternalUsername,
	})
	if err != nil {
		return 0, mapMemberErr(err)
	}
	memberUserID := uint64(id)
	if err := s.repo.InsertMemberIdentity(ctx, memberUserID, profile); err != nil {
		return 0, err
	}
	defaultLevel, err := q.GetDefaultMemberLevel(ctx, tenantID)
	if err != nil {
		return 0, mapMemberErr(err)
	}
	affected, err := q.InsertMemberTenantLink(ctx, sqlcstore.InsertMemberTenantLinkParams{
		TenantID: tenantID, MemberUserID: memberUserID, LevelID: uint64(defaultLevel.ID),
		Source: SourceRegister, CreatedBy: 0,
	})
	if err != nil {
		return 0, mapMemberErr(err)
	}
	if affected == 0 {
		return 0, ErrDuplicate
	}
	s.publish(ctx, EventUserCreated, map[string]any{"tenant_id": tenantID, "member_user_id": memberUserID})
	s.publish(ctx, EventTenantJoined, map[string]any{"tenant_id": tenantID, "member_user_id": memberUserID, "source": SourceRegister})
	return memberUserID, nil
}

// UnbindSocialIdentity removes one member binding while keeping the last login
// method when the account has no mobile.
func (s *Service) UnbindSocialIdentity(ctx context.Context, identityID uint64) error {
	row, err := s.repo.GetMemberIdentity(ctx, identityID)
	if err != nil {
		return err
	}
	user, err := s.repo.GetMemberUser(ctx, uint64(row.UserID))
	if err != nil {
		return mapMemberErr(err)
	}
	count, err := s.repo.CountMemberIdentities(ctx, uint64(row.UserID))
	if err != nil {
		return err
	}
	if user.Mobile == "" && count <= 1 {
		return ErrLastLoginMethod
	}
	return s.repo.DeleteMemberIdentity(ctx, identityID)
}

// SaveAccount updates a global member account from the platform console. It
// checks the target and the mobile uniqueness before writing anything, because
// a 4xx response still commits the request transaction: a conflict must never
// leave a half-applied profile behind.
func (s *Service) SaveAccount(ctx context.Context, id uint64, in UpdateMemberAccountInput, operatorID uint64) error {
	user, err := s.repo.GetMemberUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return mapMemberErr(err)
	}
	mobile := normalizeMobile(in.Mobile)
	if mobile != "" && mobile != user.Mobile {
		existing, lookupErr := s.repo.GetMemberUserByMobile(ctx, mobile)
		if lookupErr == nil && uint64(existing.ID) != id {
			return ErrMobileTaken
		}
		if lookupErr != nil && !errors.Is(lookupErr, sql.ErrNoRows) {
			return mapMemberErr(lookupErr)
		}
	}
	email := strings.TrimSpace(in.Email)
	if email != "" && !strings.EqualFold(email, user.Email) {
		existing, lookupErr := s.repo.GetMemberUserByEmail(ctx, email)
		if lookupErr == nil && uint64(existing.ID) != id {
			return ErrEmailTaken
		}
		if lookupErr != nil && !errors.Is(lookupErr, sql.ErrNoRows) {
			return mapMemberErr(lookupErr)
		}
	}
	if err := s.repo.UpdateAccountProfile(ctx, id, SaveMemberAccountInput{
		Nickname: in.Nickname, Email: email, Gender: in.Gender, Remark: in.Remark,
	}, operatorID); err != nil {
		return err
	}
	if mobile != "" && mobile != user.Mobile {
		if err := s.repo.UpdateMemberUserMobile(ctx, id, mobile, operatorID); err != nil {
			return err
		}
	}
	if in.Enabled != nil && *in.Enabled != user.Enabled {
		if err := s.repo.SetAccountEnabled(ctx, id, *in.Enabled, operatorID); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Event subscribers
// ---------------------------------------------------------------------------

// SubscribeEvents registers the mall.order.paid / mall.order.refunded handlers.
// Eventbus calls handlers synchronously; they swallow their own errors so a
// member failure never breaks checkout or refund.
func (s *Service) SubscribeEvents() {
	if s.app == nil || s.app.Bus == nil {
		return
	}
	s.app.Bus.Subscribe(EventOrderPaid, s.onOrderPaid)
	s.app.Bus.Subscribe(EventOrderRefunded, s.onOrderRefunded)
}

func eventUint(payload map[string]any, key string) uint64 {
	switch v := payload[key].(type) {
	case uint64:
		return v
	case int:
		if v > 0 {
			return uint64(v)
		}
	case int64:
		if v > 0 {
			return uint64(v)
		}
	case float64:
		if v > 0 {
			return uint64(v)
		}
	case json.Number:
		if n, err := strconv.ParseUint(v.String(), 10, 64); err == nil {
			return n
		}
	case string:
		if n, err := strconv.ParseUint(v, 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func eventString(payload map[string]any, key string) string {
	if v, ok := payload[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func eventPayload(ev eventbus.Event) map[string]any {
	switch v := ev.Payload.(type) {
	case map[string]any:
		return v
	case map[string]string:
		out := make(map[string]any, len(v))
		for k, val := range v {
			out[k] = val
		}
		return out
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return nil
		}
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil
		}
		return out
	}
}

func (s *Service) effectiveRate(ctx context.Context, tenantID uint64, key string) (float64, error) {
	raw, err := s.app.Auth.EffectiveConfigValueForTenant(ctx, key, tenantID)
	if errors.Is(err, store.ErrNotFound) || raw == "" {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	rate, err := strconv.ParseFloat(raw, 64)
	if err != nil || rate < 0 {
		return 0, fmt.Errorf("member: invalid setting %s=%q", key, raw)
	}
	return rate, nil
}

// calcEarn converts an amount in 分 to points/growth using tenant settings and
// the member's qualified level rate: floor(fen * rate / 100), multiply first.
func (s *Service) calcEarn(ctx context.Context, tenantID, memberUserID uint64, amountFen uint64) (int64, int64, error) {
	pointsPerYuan, err := s.effectiveRate(ctx, tenantID, SettingPointsPerYuan)
	if err != nil {
		return 0, 0, err
	}
	growthPerYuan, err := s.effectiveRate(ctx, tenantID, SettingGrowthPerYuan)
	if err != nil {
		return 0, 0, err
	}
	levelRate := 1.0
	link, err := s.repo.GetMemberTenantLink(ctx, tenantID, memberUserID)
	if err == nil {
		level, lErr := s.repo.GetLevel(ctx, tenantID, link.LevelID)
		if lErr == nil {
			if parsed, pErr := strconv.ParseFloat(level.PointsRate, 64); pErr == nil {
				levelRate = parsed
			}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, 0, mapMemberErr(err)
	}
	points := math.Floor(float64(amountFen) * pointsPerYuan * levelRate / 100)
	growth := math.Floor(float64(amountFen) * growthPerYuan / 100)
	// float64(math.MaxInt64) rounds to 2^63, so anything below it converts to
	// int64 safely; reject the rest instead of letting the conversion wrap.
	if points >= float64(math.MaxInt64) || growth >= float64(math.MaxInt64) {
		return 0, 0, errors.New("member: earn overflow")
	}
	return int64(points), int64(growth), nil
}

func (s *Service) onOrderPaid(ctx context.Context, ev eventbus.Event) error {
	payload := eventPayload(ev)
	if payload == nil {
		return nil
	}
	tenantID := eventUint(payload, "tenant_id")
	memberUserID := eventUint(payload, "member_user_id")
	orderNo := eventString(payload, "order_no")
	amountFen := eventUint(payload, "pay_amount_fen")
	if tenantID == 0 || memberUserID == 0 || orderNo == "" {
		logx.Errorf("member: drop %s with incomplete payload", EventOrderPaid)
		return nil
	}
	// Event handlers run outside an HTTP tenant session. Open the platform
	// transaction first so settings and level-rate reads share its tenant
	// session; every query still passes the explicit tenant_id from the payload.
	txCtx, tx, err := s.repo.platformTx(ctx, tenantID)
	if err != nil {
		logx.Errorf("member: %s begin tx: %v", EventOrderPaid, err)
		return nil
	}
	defer func() { _ = tx.Rollback() }()
	points, growth, err := s.calcEarn(txCtx, tenantID, memberUserID, amountFen)
	if err != nil {
		logx.Errorf("member: %s calc earn: %v", EventOrderPaid, err)
		return nil
	}
	res, err := s.ApplyValue(txCtx, store.Queries(txCtx, tx), ApplyValueInput{
		TenantID: tenantID, MemberUserID: memberUserID,
		BizType: BizOrderEarn, BizNo: orderNo,
		PointsDelta: points, GrowthDelta: growth,
	})
	if err != nil {
		logx.Errorf("member: %s apply: %v", EventOrderPaid, err)
		return nil
	}
	if err := tx.Commit(); err != nil {
		logx.Errorf("member: %s commit: %v", EventOrderPaid, err)
		return nil
	}
	if !res.Idempotent {
		s.publish(ctx, EventPointsChanged, map[string]any{
			"tenant_id": tenantID, "member_user_id": memberUserID,
			"points_delta": points, "growth_delta": growth,
			"points_after": res.PointsAfter, "growth_after": res.GrowthAfter,
			"biz_type": BizOrderEarn, "biz_no": orderNo,
		})
		if res.LevelChanged {
			s.publish(ctx, EventLevelChanged, map[string]any{
				"tenant_id": tenantID, "member_user_id": memberUserID,
				"from_level_id": res.OldLevelID, "to_level_id": res.LevelIDAfter,
				"growth": res.GrowthAfter,
			})
		}
	}
	return nil
}

func (s *Service) onOrderRefunded(ctx context.Context, ev eventbus.Event) error {
	payload := eventPayload(ev)
	if payload == nil {
		return nil
	}
	tenantID := eventUint(payload, "tenant_id")
	memberUserID := eventUint(payload, "member_user_id")
	orderNo := eventString(payload, "order_no")
	refundNo := eventString(payload, "refund_no")
	amountFen := eventUint(payload, "refund_amount_fen")
	if tenantID == 0 || memberUserID == 0 || refundNo == "" {
		logx.Errorf("member: drop %s with incomplete payload", EventOrderRefunded)
		return nil
	}
	txCtx, tx, err := s.repo.platformTx(ctx, tenantID)
	if err != nil {
		logx.Errorf("member: %s begin tx: %v", EventOrderRefunded, err)
		return nil
	}
	defer func() { _ = tx.Rollback() }()
	points, growth, err := s.calcEarn(txCtx, tenantID, memberUserID, amountFen)
	if err != nil {
		logx.Errorf("member: %s calc earn: %v", EventOrderRefunded, err)
		return nil
	}
	res, err := s.ApplyValue(txCtx, store.Queries(txCtx, tx), ApplyValueInput{
		TenantID: tenantID, MemberUserID: memberUserID,
		BizType: BizOrderRefund, BizNo: refundNo,
		PointsDelta: -points, GrowthDelta: -growth,
		Remark: orderNo,
	})
	if err != nil && !errors.Is(err, ErrInsufficientPoints) {
		logx.Errorf("member: %s apply: %v", EventOrderRefunded, err)
		return nil
	}
	if err != nil {
		// No negative balance: clamp both deltas and record what was actually
		// deducted. Growth/points are floored to zero inside ApplyValue.
		link, lErr := store.Queries(txCtx, tx).GetMemberTenantLink(txCtx, sqlcstore.GetMemberTenantLinkParams{
			TenantID: tenantID, MemberUserID: memberUserID,
		})
		if lErr != nil {
			logx.Errorf("member: %s clamp read: %v", EventOrderRefunded, lErr)
			return nil
		}
		res, err = s.ApplyValue(txCtx, store.Queries(txCtx, tx), ApplyValueInput{
			TenantID: tenantID, MemberUserID: memberUserID,
			BizType: BizOrderRefund, BizNo: refundNo,
			PointsDelta: -link.Points, GrowthDelta: -link.Growth,
			Remark: orderNo,
		})
		if err != nil {
			logx.Errorf("member: %s clamp apply: %v", EventOrderRefunded, err)
			return nil
		}
	}
	if err := tx.Commit(); err != nil {
		logx.Errorf("member: %s commit: %v", EventOrderRefunded, err)
		return nil
	}
	if !res.Idempotent {
		s.publish(ctx, EventPointsChanged, map[string]any{
			"tenant_id": tenantID, "member_user_id": memberUserID,
			"biz_type": BizOrderRefund, "biz_no": refundNo,
			"points_after": res.PointsAfter, "growth_after": res.GrowthAfter,
		})
	}
	return nil
}

func (s *Service) publish(ctx context.Context, name string, payload map[string]any) {
	if s.app == nil || s.app.Bus == nil {
		return
	}
	if err := s.app.Bus.Publish(ctx, eventbus.Event{Name: name, Source: "member", Payload: payload}); err != nil {
		logx.Errorf("member: publish %s: %v", name, err)
	}
}
