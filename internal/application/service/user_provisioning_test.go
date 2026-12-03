package service

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	apprepo "github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type provisioningUserRepo struct {
	interfaces.UserRepository
	created       *types.User
	updatedTenant uint64
	listAdminErr  error
}

func (r *provisioningUserRepo) ListSystemAdmins(context.Context, int, int) ([]*types.User, int64, error) {
	return nil, 0, r.listAdminErr
}

func (r *provisioningUserRepo) GetUserByEmail(context.Context, string) (*types.User, error) {
	return nil, nil
}

func (r *provisioningUserRepo) GetUserByUsername(context.Context, string) (*types.User, error) {
	return nil, nil
}

func (r *provisioningUserRepo) CreateUser(_ context.Context, user *types.User) error {
	copy := *user
	r.created = &copy
	return nil
}

func (r *provisioningUserRepo) UpdateUser(_ context.Context, user *types.User) error {
	r.updatedTenant = user.TenantID
	return nil
}

type provisioningTenantService struct {
	interfaces.TenantService
	createCalls int
}

func (s *provisioningTenantService) CreateTenant(context.Context, *types.Tenant) (*types.Tenant, error) {
	s.createCalls++
	return &types.Tenant{ID: 99}, nil
}

func (s *provisioningTenantService) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return &types.Tenant{ID: id}, nil
}

type provisioningMemberService struct {
	interfaces.TenantMemberService
	members []*types.TenantMember
}

func (s *provisioningMemberService) ListByUser(context.Context, string) ([]*types.TenantMember, error) {
	return s.members, nil
}

func TestUserServiceRegisterTenantlessSkipsTenantCreation(t *testing.T) {
	repo := &provisioningUserRepo{}
	tenantSvc := &provisioningTenantService{}
	svc := &userService{userRepo: repo, tenantService: tenantSvc}

	user, err := svc.Register(context.Background(), &types.RegisterRequest{
		Username:           "alice",
		Email:              "alice@example.com",
		Password:           "supersecret",
		TenantProvisioning: types.TenantProvisioningTenantless,
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if tenantSvc.createCalls != 0 {
		t.Fatalf("tenant create calls = %d, want 0", tenantSvc.createCalls)
	}
	if user.TenantID != 0 || repo.created == nil || repo.created.TenantID != 0 {
		t.Fatalf("tenantless user persisted with tenant: user=%d created=%v", user.TenantID, repo.created)
	}
}

func TestResolveLoginTenantIDRepairsTenantlessUserWithMembership(t *testing.T) {
	repo := &provisioningUserRepo{}
	tenantSvc := &provisioningTenantService{}
	memberSvc := &provisioningMemberService{members: []*types.TenantMember{
		{TenantID: 42, Status: types.TenantMemberStatusActive},
	}}
	svc := &userService{userRepo: repo, tenantService: tenantSvc, memberService: memberSvc}
	user := &types.User{ID: "alice", TenantID: 0}

	if got := svc.resolveLoginTenantID(context.Background(), user); got != 42 {
		t.Fatalf("resolved tenant = %d, want 42", got)
	}
	if repo.updatedTenant != 42 || user.TenantID != 42 {
		t.Fatalf("repair was not persisted: repo=%d user=%d", repo.updatedTenant, user.TenantID)
	}
}

// membershipLookupService lets tests control GetMembership independently
// of ListByUser so we can simulate "home tenant pointer is stale after
// RemoveMember" without also inventing residual membership rows.
type membershipLookupService struct {
	interfaces.TenantMemberService
	members  []*types.TenantMember
	byTenant map[uint64]*types.TenantMember
	listErr  error
	getErr   error
}

func (s *membershipLookupService) ListByUser(context.Context, string) ([]*types.TenantMember, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.members, nil
}

func (s *membershipLookupService) GetMembership(_ context.Context, _ string, tenantID uint64) (*types.TenantMember, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	if s.byTenant != nil {
		return s.byTenant[tenantID], nil
	}
	for _, m := range s.members {
		if m != nil && m.TenantID == tenantID {
			return m, nil
		}
	}
	return nil, nil
}

func TestHomeOrFirstMembershipTenantClearsStaleHome(t *testing.T) {
	repo := &provisioningUserRepo{}
	tenantSvc := &provisioningTenantService{}
	// Home still points at tenant 7, but the membership is gone. Another
	// active membership on tenant 42 must become the new home.
	memberSvc := &membershipLookupService{
		members: []*types.TenantMember{
			{TenantID: 42, Status: types.TenantMemberStatusActive},
		},
		byTenant: map[uint64]*types.TenantMember{},
	}
	svc := &userService{userRepo: repo, tenantService: tenantSvc, memberService: memberSvc}
	stalePref := uint64(7)
	user := &types.User{
		ID:       "alice",
		TenantID: 7,
		Preferences: types.UserPreferences{
			LastActiveTenantID: &stalePref,
		},
	}

	if got := svc.homeOrFirstMembershipTenant(context.Background(), user); got != 42 {
		t.Fatalf("resolved tenant = %d, want 42", got)
	}
	if user.TenantID != 42 {
		t.Fatalf("in-memory TenantID = %d, want 42 after repair", user.TenantID)
	}
	if user.Preferences.LastActiveTenantID != nil {
		t.Fatalf("LastActiveTenantID = %v, want nil after stale home clear", user.Preferences.LastActiveTenantID)
	}
	if repo.updatedTenant != 42 {
		t.Fatalf("persisted tenant = %d, want 42", repo.updatedTenant)
	}
}

func TestHomeOrFirstMembershipTenantKeepsValidHome(t *testing.T) {
	memberSvc := &membershipLookupService{
		byTenant: map[uint64]*types.TenantMember{
			7: {TenantID: 7, Status: types.TenantMemberStatusActive},
		},
	}
	svc := &userService{memberService: memberSvc}
	user := &types.User{ID: "alice", TenantID: 7}

	if got := svc.homeOrFirstMembershipTenant(context.Background(), user); got != 7 {
		t.Fatalf("resolved tenant = %d, want 7", got)
	}
	if user.TenantID != 7 {
		t.Fatalf("TenantID mutated to %d, want 7", user.TenantID)
	}
}

func TestBuildLoginMembershipsDoesNotSynthFromStaleHome(t *testing.T) {
	// Reproduces #2586: membership table is authoritative and empty after
	// RemoveMember, but users.tenant_id still points at the removed space.
	// The space switcher must NOT receive a synthesised membership row.
	memberSvc := &membershipLookupService{members: nil}
	svc := &userService{memberService: memberSvc}
	user := &types.User{ID: "alice", TenantID: 7}
	active := &types.Tenant{ID: 7, Name: "Removed Space"}

	got := svc.BuildLoginMemberships(context.Background(), user, active)
	if got == nil {
		t.Fatal("memberships must be non-nil (empty array contract)")
	}
	if len(got) != 0 {
		t.Fatalf("memberships = %#v, want empty (no synth from stale TenantID)", got)
	}
}

func TestBuildLoginMembershipsSynthsWhenMemberServiceMissing(t *testing.T) {
	// Partial DI graphs (tests / legacy wiring) still get the single-row
	// fallback so login responses keep a stable shape.
	svc := &userService{}
	user := &types.User{ID: "alice", TenantID: 7}
	active := &types.Tenant{ID: 7, Name: "Home"}

	got := svc.BuildLoginMemberships(context.Background(), user, active)
	if len(got) != 1 || got[0].TenantID != 7 || got[0].TenantName != "Home" {
		t.Fatalf("fallback memberships = %#v", got)
	}
}

func newBootstrapUserRepo(t *testing.T) interfaces.UserRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "users.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&types.User{}); err != nil {
		t.Fatalf("migrate users: %v", err)
	}
	return apprepo.NewUserRepository(db)
}

func TestUserServiceRegisterPromotesBootstrapSystemAdmin(t *testing.T) {
	ctx := context.Background()

	t.Run("promotes matching email case-insensitively when no system admin exists", func(t *testing.T) {
		t.Setenv(BootstrapSystemAdminEmailEnv, "  Admin@Example.com ")
		repo := newBootstrapUserRepo(t)
		svc := &userService{userRepo: repo, tenantService: &provisioningTenantService{}}

		user, err := svc.Register(ctx, &types.RegisterRequest{
			Username:           "admin",
			Email:              "admin@example.com",
			Password:           "password123",
			TenantProvisioning: types.TenantProvisioningTenantless,
		})
		if err != nil {
			t.Fatalf("Register failed: %v", err)
		}
		if !user.IsSystemAdmin {
			t.Fatal("expected returned user to be promoted to system admin")
		}
		stored, err := repo.GetUserByEmail(ctx, "admin@example.com")
		if err != nil {
			t.Fatalf("GetUserByEmail: %v", err)
		}
		if !stored.IsSystemAdmin {
			t.Fatal("expected persisted user row to have is_system_admin=true")
		}
	})

	t.Run("does not promote non-matching email", func(t *testing.T) {
		t.Setenv(BootstrapSystemAdminEmailEnv, "admin@example.com")
		repo := newBootstrapUserRepo(t)
		svc := &userService{userRepo: repo, tenantService: &provisioningTenantService{}}

		user, err := svc.Register(ctx, &types.RegisterRequest{
			Username:           "alice",
			Email:              "alice@example.com",
			Password:           "password123",
			TenantProvisioning: types.TenantProvisioningTenantless,
		})
		if err != nil {
			t.Fatalf("Register failed: %v", err)
		}
		if user.IsSystemAdmin {
			t.Fatal("non-matching email should not be promoted")
		}
	})

	t.Run("does not promote when a system admin already exists", func(t *testing.T) {
		t.Setenv(BootstrapSystemAdminEmailEnv, "second-admin@example.com")
		repo := newBootstrapUserRepo(t)
		if err := repo.CreateUser(ctx, &types.User{
			ID:            "existing-admin",
			Username:      "existing",
			Email:         "existing@example.com",
			PasswordHash:  "hash",
			IsActive:      true,
			IsSystemAdmin: true,
		}); err != nil {
			t.Fatalf("seed existing admin: %v", err)
		}
		svc := &userService{userRepo: repo, tenantService: &provisioningTenantService{}}

		user, err := svc.Register(ctx, &types.RegisterRequest{
			Username:           "second",
			Email:              "second-admin@example.com",
			Password:           "password123",
			TenantProvisioning: types.TenantProvisioningTenantless,
		})
		if err != nil {
			t.Fatalf("Register failed: %v", err)
		}
		if user.IsSystemAdmin {
			t.Fatal("matching email must not be promoted when an admin already exists")
		}
	})

	t.Run("fails closed when ListSystemAdmins returns an error", func(t *testing.T) {
		t.Setenv(BootstrapSystemAdminEmailEnv, "admin@example.com")
		repo := &provisioningUserRepo{listAdminErr: errors.New("db unavailable")}
		svc := &userService{userRepo: repo, tenantService: &provisioningTenantService{}}

		user, err := svc.Register(ctx, &types.RegisterRequest{
			Username:           "admin",
			Email:              "admin@example.com",
			Password:           "password123",
			TenantProvisioning: types.TenantProvisioningTenantless,
		})
		if err != nil {
			t.Fatalf("Register should still succeed on best-effort bootstrap error: %v", err)
		}
		if user.IsSystemAdmin {
			t.Fatal("bootstrap check error must fail closed without granting admin")
		}
	})
}

// ---------------------------------------------------------------------------
// LDAP displayName & group workspace sync tests
// ---------------------------------------------------------------------------

type ldapSyncUserRepo struct {
	interfaces.UserRepository
	users map[string]types.User
}

func cloneTestUser(u types.User) *types.User {
	cp := u
	if u.Preferences.OidcOnlyLogin != nil {
		v := *u.Preferences.OidcOnlyLogin
		cp.Preferences.OidcOnlyLogin = &v
	}
	if u.Preferences.LastActiveTenantID != nil {
		v := *u.Preferences.LastActiveTenantID
		cp.Preferences.LastActiveTenantID = &v
	}
	return &cp
}

func (r *ldapSyncUserRepo) ListSystemAdmins(context.Context, int, int) ([]*types.User, int64, error) {
	return nil, 0, nil
}

func (r *ldapSyncUserRepo) GetUserByID(_ context.Context, id string) (*types.User, error) {
	u, ok := r.users[id]
	if !ok {
		return nil, apprepo.ErrUserNotFound
	}
	return cloneTestUser(u), nil
}

func (r *ldapSyncUserRepo) GetUserByEmail(_ context.Context, email string) (*types.User, error) {
	for _, u := range r.users {
		if strings.EqualFold(u.Email, email) {
			return cloneTestUser(u), nil
		}
	}
	return nil, apprepo.ErrUserNotFound
}

func (r *ldapSyncUserRepo) GetUserByUsername(_ context.Context, username string) (*types.User, error) {
	for _, u := range r.users {
		if u.Username == username {
			return cloneTestUser(u), nil
		}
	}
	return nil, apprepo.ErrUserNotFound
}

func (r *ldapSyncUserRepo) CreateUser(_ context.Context, user *types.User) error {
	if r.users == nil {
		r.users = make(map[string]types.User)
	}
	r.users[user.ID] = *cloneTestUser(*user)
	return nil
}

func (r *ldapSyncUserRepo) UpdateUser(_ context.Context, user *types.User) error {
	if r.users == nil {
		r.users = make(map[string]types.User)
	}
	r.users[user.ID] = *cloneTestUser(*user)
	return nil
}

func (r *ldapSyncUserRepo) DeleteUser(_ context.Context, id string) error {
	delete(r.users, id)
	return nil
}

type ldapSyncTenantService struct {
	interfaces.TenantService
	tenants map[uint64]*types.Tenant
	order   []uint64
	nextID  uint64
}

func newLDAPSyncTenantService(initial ...*types.Tenant) *ldapSyncTenantService {
	svc := &ldapSyncTenantService{
		tenants: make(map[uint64]*types.Tenant),
		nextID:  100,
	}
	for _, t := range initial {
		cp := *t
		svc.tenants[cp.ID] = &cp
		svc.order = append(svc.order, cp.ID)
		if cp.ID >= svc.nextID {
			svc.nextID = cp.ID + 1
		}
	}
	return svc
}

func (s *ldapSyncTenantService) CreateTenant(_ context.Context, tenant *types.Tenant) (*types.Tenant, error) {
	cp := *tenant
	if cp.ID == 0 {
		if s.nextID == 0 {
			s.nextID = 100
		}
		cp.ID = s.nextID
		s.nextID++
	}
	if cp.Status == "" {
		cp.Status = "active"
	}
	if s.tenants == nil {
		s.tenants = make(map[uint64]*types.Tenant)
	}
	s.tenants[cp.ID] = &cp
	s.order = append(s.order, cp.ID)
	ret := cp
	return &ret, nil
}

func (s *ldapSyncTenantService) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	t, ok := s.tenants[id]
	if !ok {
		return nil, errors.New("tenant not found")
	}
	cp := *t
	return &cp, nil
}

func (s *ldapSyncTenantService) GetTenantsByIDs(_ context.Context, ids []uint64) (map[uint64]*types.Tenant, error) {
	out := make(map[uint64]*types.Tenant, len(ids))
	for _, id := range ids {
		if t, ok := s.tenants[id]; ok {
			cp := *t
			out[id] = &cp
		}
	}
	return out, nil
}

func (s *ldapSyncTenantService) ListAllTenants(context.Context) ([]*types.Tenant, error) {
	out := make([]*types.Tenant, 0, len(s.order))
	for _, id := range s.order {
		if t, ok := s.tenants[id]; ok {
			cp := *t
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (s *ldapSyncTenantService) DeleteTenant(_ context.Context, id uint64) error {
	delete(s.tenants, id)
	return nil
}

type ldapSyncMemberService struct {
	interfaces.TenantMemberService
	members  []*types.TenantMember
	userRepo interfaces.UserRepository
}

func (s *ldapSyncMemberService) AddMember(
	_ context.Context,
	userID string,
	tenantID uint64,
	role types.TenantRole,
	invitedBy *string,
) (*types.TenantMember, error) {
	for _, m := range s.members {
		if m.UserID == userID && m.TenantID == tenantID {
			return nil, ErrMembershipAlreadyExists
		}
	}
	m := &types.TenantMember{
		UserID:    userID,
		TenantID:  tenantID,
		Role:      role,
		Status:    types.TenantMemberStatusActive,
		InvitedBy: invitedBy,
	}
	s.members = append(s.members, m)
	cp := *m
	return &cp, nil
}

func (s *ldapSyncMemberService) EnsureOwner(_ context.Context, userID string, tenantID uint64) (*types.TenantMember, error) {
	for _, m := range s.members {
		if m.UserID == userID && m.TenantID == tenantID {
			cp := *m
			return &cp, nil
		}
	}
	m := &types.TenantMember{
		UserID:   userID,
		TenantID: tenantID,
		Role:     types.TenantRoleOwner,
		Status:   types.TenantMemberStatusActive,
	}
	s.members = append(s.members, m)
	cp := *m
	return &cp, nil
}

func (s *ldapSyncMemberService) GetMembership(_ context.Context, userID string, tenantID uint64) (*types.TenantMember, error) {
	for _, m := range s.members {
		if m.UserID == userID && m.TenantID == tenantID {
			cp := *m
			return &cp, nil
		}
	}
	return nil, nil
}

func (s *ldapSyncMemberService) ListByUser(_ context.Context, userID string) ([]*types.TenantMember, error) {
	var out []*types.TenantMember
	for _, m := range s.members {
		if m.UserID == userID {
			cp := *m
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (s *ldapSyncMemberService) RemoveMember(ctx context.Context, userID string, tenantID uint64) error {
	idx := -1
	var target *types.TenantMember
	ownerCount := 0
	for i, m := range s.members {
		if m.TenantID == tenantID && m.Role == types.TenantRoleOwner && m.Status == types.TenantMemberStatusActive {
			ownerCount++
		}
		if m.UserID == userID && m.TenantID == tenantID {
			idx = i
			target = m
		}
	}
	if idx == -1 || target == nil {
		return ErrMembershipNotFound
	}
	if target.Role == types.TenantRoleOwner && ownerCount <= 1 {
		return ErrLastOwner
	}
	s.members = append(s.members[:idx], s.members[idx+1:]...)
	if s.userRepo != nil {
		if u, err := s.userRepo.GetUserByID(ctx, userID); err == nil && u != nil {
			changed := false
			if u.TenantID == tenantID {
				u.TenantID = 0
				changed = true
			}
			if u.Preferences.LastActiveTenantID != nil && *u.Preferences.LastActiveTenantID == tenantID {
				u.Preferences.LastActiveTenantID = nil
				changed = true
			}
			if changed {
				_ = s.userRepo.UpdateUser(ctx, u)
			}
		}
	}
	return nil
}

type ldapSyncAuthProviderService struct {
	interfaces.PlatformAuthProviderService
	cfg  *types.ResolvedLDAPConfig
	info *types.LDAPUserInfo
}

func (s *ldapSyncAuthProviderService) ResolveLDAPConfig(context.Context) *types.ResolvedLDAPConfig {
	return s.cfg
}

func (s *ldapSyncAuthProviderService) AuthenticateLDAP(context.Context, string, string) (*types.LDAPUserInfo, error) {
	return s.info, nil
}

func membershipRoleMap(memberships []types.Membership) map[uint64]types.Membership {
	out := make(map[uint64]types.Membership, len(memberships))
	for _, m := range memberships {
		out[m.TenantID] = m
	}
	return out
}

func TestLDAPFirstLoginSyncsDisplayNamePersonalAndGroupWorkspaces(t *testing.T) {
	ctx := context.Background()
	userRepo := &ldapSyncUserRepo{users: map[string]types.User{}}
	tenantSvc := newLDAPSyncTenantService(&types.Tenant{ID: 50, Name: "产品空间", Status: "active"})
	memberSvc := &ldapSyncMemberService{userRepo: userRepo}
	authSvc := &ldapSyncAuthProviderService{
		cfg: &types.ResolvedLDAPConfig{
			LDAPProviderSettings: types.LDAPProviderSettings{
				Enabled:        true,
				AutoCreateUser: true,
				GroupMappings: []types.LDAPGroupMapping{
					{Group: "研发部", TenantName: "研发中心"},
					{Group: "CN=产品部,OU=Groups,DC=example,DC=com", TenantID: 50, TenantName: "产品空间"},
				},
			},
		},
		info: &types.LDAPUserInfo{
			Username:    "zhangsan",
			Email:       "zhangsan@example.com",
			DisplayName: "张三",
			Groups: []string{
				"CN=研发部,OU=Groups,DC=example,DC=com",
				"CN=未映射组,OU=Groups,DC=example,DC=com",
			},
		},
	}
	svc := &userService{
		userRepo:        userRepo,
		tokenRepo:       &stubAuthTokenRepo{},
		tenantService:   tenantSvc,
		memberService:   memberSvc,
		authProviderSvc: authSvc,
	}

	resp, err := svc.Login(ctx, &types.LoginRequest{
		Email:    "zhangsan",
		Password: "dir-password",
	})
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if !resp.Success {
		t.Fatalf("Login unsuccessful: %s", resp.Message)
	}
	if resp.User == nil || resp.User.Username != "张三" {
		t.Fatalf("Username = %v, want 张三", resp.User)
	}
	if resp.User.AuthSource != types.AccountAuthSourceLDAP {
		t.Fatalf("AuthSource = %q, want %q", resp.User.AuthSource, types.AccountAuthSourceLDAP)
	}
	if resp.ActiveTenant == nil || resp.ActiveTenant.Name != "张三's Workspace" {
		t.Fatalf("ActiveTenant = %#v, want personal workspace 张三's Workspace", resp.ActiveTenant)
	}

	roles := membershipRoleMap(resp.Memberships)
	if len(roles) != 2 {
		t.Fatalf("len(Memberships) = %d, want 2 (personal + 研发中心): %#v", len(roles), resp.Memberships)
	}
	if personal, ok := roles[resp.ActiveTenant.ID]; !ok || personal.Role != types.TenantRoleOwner {
		t.Fatalf("personal membership = %#v, want owner", personal)
	}
	var sharedID uint64
	for id, m := range roles {
		if id != resp.ActiveTenant.ID {
			sharedID = id
			if m.TenantName != "研发中心" || m.Role != types.TenantRoleViewer {
				t.Fatalf("shared membership = %#v, want 研发中心 viewer", m)
			}
		}
	}
	if sharedID == 0 {
		t.Fatal("expected shared workspace membership")
	}
	if _, joinedUnmatched := roles[50]; joinedUnmatched {
		t.Fatal("user should not join unmatched workspace 50")
	}
}

func TestLDAPReloginUpdatesDisplayNamePreservesUpgradesAndRemovesDepartedGroups(t *testing.T) {
	ctx := context.Background()
	externalOnly := true
	const (
		personalID uint64 = 10
		devID      uint64 = 20
		productID  uint64 = 30
		unmappedID uint64 = 40
		designID   uint64 = 50
	)
	lastActive := productID
	userRepo := &ldapSyncUserRepo{
		users: map[string]types.User{
			"u-1": {
				ID:           "u-1",
				Username:     "张三",
				Email:        "zhangsan@example.com",
				PasswordHash: "$2a$10$randomunusedhash",
				TenantID:     personalID,
				IsActive:     true,
				AuthSource:   types.AccountAuthSourceLDAP,
				Preferences: types.UserPreferences{
					OidcOnlyLogin:      &externalOnly,
					LastActiveTenantID: &lastActive,
				},
			},
			"u-other": {
				ID:       "u-other",
				Username: "已占用名字",
				Email:    "other@example.com",
				IsActive: true,
			},
		},
	}
	tenantSvc := newLDAPSyncTenantService(
		&types.Tenant{ID: personalID, Name: "张三's Workspace", Status: "active"},
		&types.Tenant{ID: devID, Name: "研发中心", Status: "active"},
		&types.Tenant{ID: productID, Name: "产品空间", Status: "active"},
		&types.Tenant{ID: unmappedID, Name: "跨部门项目", Status: "active"},
		&types.Tenant{ID: designID, Name: "设计中心", Status: "active"},
	)
	memberSvc := &ldapSyncMemberService{
		userRepo: userRepo,
		members: []*types.TenantMember{
			{UserID: "u-1", TenantID: personalID, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
			// Manually upgraded by admin from viewer -> admin: must be preserved while user stays in 研发部.
			{UserID: "u-1", TenantID: devID, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
			{UserID: "u-1", TenantID: productID, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive},
			{UserID: "u-1", TenantID: unmappedID, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
		},
	}
	authSvc := &ldapSyncAuthProviderService{
		cfg: &types.ResolvedLDAPConfig{
			LDAPProviderSettings: types.LDAPProviderSettings{
				Enabled:        true,
				AutoCreateUser: true,
				GroupMappings: []types.LDAPGroupMapping{
					{Group: "研发部", TenantID: devID, TenantName: "研发中心"},
					{Group: "CN=产品部,OU=Groups,DC=example,DC=com", TenantID: productID, TenantName: "产品空间"},
					{Group: "设计部", TenantID: designID, TenantName: "设计中心"},
				},
			},
		},
		info: &types.LDAPUserInfo{
			Username:    "zhangsan",
			Email:       "zhangsan@example.com",
			DisplayName: "张三丰",
			Groups: []string{
				"CN=研发部,OU=Groups,DC=example,DC=com",
				"CN=设计部,OU=Groups,DC=example,DC=com",
			},
		},
	}
	svc := &userService{
		userRepo:        userRepo,
		tokenRepo:       &stubAuthTokenRepo{},
		tenantService:   tenantSvc,
		memberService:   memberSvc,
		authProviderSvc: authSvc,
	}

	// Path (a): Login LDAP fallback when authenticating with bound email.
	resp, err := svc.Login(ctx, &types.LoginRequest{
		Email:    "zhangsan@example.com",
		Password: "dir-password",
	})
	if err != nil || !resp.Success {
		t.Fatalf("Login fallback failed: resp=%#v err=%v", resp, err)
	}
	if resp.User.Username != "张三丰" {
		t.Fatalf("Username = %q, want 张三丰", resp.User.Username)
	}
	if resp.ActiveTenant == nil || resp.ActiveTenant.ID != personalID {
		t.Fatalf("ActiveTenant = %#v, want fallback to personal workspace %d after productID removal", resp.ActiveTenant, personalID)
	}
	if resp.User.Preferences.LastActiveTenantID != nil {
		t.Fatalf("LastActiveTenantID = %v, want nil after removed tenant", resp.User.Preferences.LastActiveTenantID)
	}
	roles := membershipRoleMap(resp.Memberships)
	if len(roles) != 4 {
		t.Fatalf("len(Memberships) = %d, want 4: %#v", len(roles), resp.Memberships)
	}
	if roles[personalID].Role != types.TenantRoleOwner {
		t.Fatalf("personal role = %q, want owner", roles[personalID].Role)
	}
	if roles[devID].Role != types.TenantRoleAdmin {
		t.Fatalf("dev role = %q, want preserved admin", roles[devID].Role)
	}
	if roles[unmappedID].Role != types.TenantRoleContributor {
		t.Fatalf("unmapped role = %q, want preserved contributor", roles[unmappedID].Role)
	}
	if roles[designID].Role != types.TenantRoleViewer {
		t.Fatalf("design role = %q, want newly granted viewer", roles[designID].Role)
	}
	if _, stillInProduct := roles[productID]; stillInProduct {
		t.Fatal("departed group workspace 产品空间 should have been removed")
	}

	// Path (b): loginViaLDAPProvisioning existing-user branch (e.g. logging in with
	// sAMAccountName "zhangsan" which differs from Username "张三丰"), plus leaving
	// 研发部 (even though role was admin) and colliding displayName warning.
	authSvc.info = &types.LDAPUserInfo{
		Username:    "zhangsan",
		Email:       "zhangsan@example.com",
		DisplayName: "已占用名字",
		Groups:      []string{"设计部"},
	}
	resp2, err := svc.Login(ctx, &types.LoginRequest{
		Email:    "zhangsan",
		Password: "dir-password",
	})
	if err != nil || !resp2.Success {
		t.Fatalf("Login via provisioning existing-email path failed: resp=%#v err=%v", resp2, err)
	}
	if resp2.User.Username != "张三丰" {
		t.Fatalf("Username = %q, want preserved 张三丰 when displayName collides", resp2.User.Username)
	}
	roles2 := membershipRoleMap(resp2.Memberships)
	if _, stillInDev := roles2[devID]; stillInDev {
		t.Fatal("departed non-owner group workspace 研发中心 should have been removed")
	}
	if len(roles2) != 3 {
		t.Fatalf("len(Memberships) = %d, want 3 (personal, unmapped, design): %#v", len(roles2), resp2.Memberships)
	}
}

func TestLDAPGroupSyncPreservesOwnerAndClearsRemovedHomeInTenantlessMode(t *testing.T) {
	ctx := context.Background()
	userRepo := &ldapSyncUserRepo{users: map[string]types.User{}}
	tenantSvc := newLDAPSyncTenantService(
		&types.Tenant{ID: 10, Name: "小组A", Status: "active"},
		&types.Tenant{ID: 20, Name: "小组B", Status: "active"},
		&types.Tenant{ID: 30, Name: "自有映射空间", Status: "active"},
	)
	memberSvc := &ldapSyncMemberService{userRepo: userRepo}
	authSvc := &ldapSyncAuthProviderService{
		cfg: &types.ResolvedLDAPConfig{
			LDAPProviderSettings: types.LDAPProviderSettings{
				Enabled:           true,
				AutoCreateUser:    true,
				DefaultTenantMode: string(types.TenantProvisioningTenantless),
				GroupMappings: []types.LDAPGroupMapping{
					{Group: "GroupA", TenantID: 10},
					{Group: "GroupB", TenantID: 20},
					{Group: "GroupOwned", TenantID: 30},
				},
			},
		},
		info: &types.LDAPUserInfo{
			Username:    "lisi",
			Email:       "lisi@example.com",
			DisplayName: "李四",
			Groups:      []string{"GroupA"},
		},
	}
	svc := &userService{
		userRepo:        userRepo,
		tokenRepo:       &stubAuthTokenRepo{},
		tenantService:   tenantSvc,
		memberService:   memberSvc,
		authProviderSvc: authSvc,
	}

	resp1, err := svc.Login(ctx, &types.LoginRequest{Email: "lisi", Password: "pw"})
	if err != nil || !resp1.Success {
		t.Fatalf("first tenantless login failed: resp=%#v err=%v", resp1, err)
	}
	if resp1.ActiveTenant == nil || resp1.ActiveTenant.ID != 10 {
		t.Fatalf("ActiveTenant = %#v, want 10", resp1.ActiveTenant)
	}

	// Simulate user being made owner of mapped tenant 30, then leaving GroupA and GroupOwned and joining GroupB.
	if _, err := memberSvc.EnsureOwner(ctx, resp1.User.ID, 30); err != nil {
		t.Fatalf("EnsureOwner: %v", err)
	}
	authSvc.info = &types.LDAPUserInfo{
		Username:    "lisi",
		Email:       "lisi@example.com",
		DisplayName: "李四",
		Groups:      []string{"GroupB"},
	}

	resp2, err := svc.Login(ctx, &types.LoginRequest{Email: "lisi@example.com", Password: "pw"})
	if err != nil || !resp2.Success {
		t.Fatalf("second tenantless login failed: resp=%#v err=%v", resp2, err)
	}
	roles2 := membershipRoleMap(resp2.Memberships)
	if _, has10 := roles2[10]; has10 {
		t.Fatal("tenant 10 should be removed after leaving GroupA")
	}
	if roles2[20].Role != types.TenantRoleViewer {
		t.Fatalf("tenant 20 role = %q, want viewer", roles2[20].Role)
	}
	if roles2[30].Role != types.TenantRoleOwner {
		t.Fatalf("owner membership on tenant 30 must never be removed, got %#v", roles2[30])
	}
	if resp2.ActiveTenant == nil || resp2.ActiveTenant.ID != 30 {
		t.Fatalf("ActiveTenant = %#v, want 30 (earliest remaining active membership after stale home 10 was cleared)", resp2.ActiveTenant)
	}
}
