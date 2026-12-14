package permissions

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"vaultsync/backend/internal/auth"
)

type fakeLookup struct {
	userDepts map[uuid.UUID]*uuid.UUID
	chains    map[uuid.UUID][]FolderAccessInfo
}

func (f *fakeLookup) GetUserDepartmentID(_ context.Context, userID uuid.UUID) (*uuid.UUID, error) {
	return f.userDepts[userID], nil
}

func (f *fakeLookup) GetFolderAccessChain(_ context.Context, folderID uuid.UUID) ([]FolderAccessInfo, error) {
	c, ok := f.chains[folderID]
	if !ok {
		return nil, ErrFolderNotFound
	}
	return c, nil
}

func TestPermissionChecks(t *testing.T) {
	adminID := uuid.New()
	ownerID := uuid.New()
	aliceID := uuid.New()
	bobID := uuid.New()
	engDeptID := uuid.New()
	rootFolderID := uuid.New()
	childFolderID := uuid.New()

	lookup := &fakeLookup{
		userDepts: map[uuid.UUID]*uuid.UUID{
			aliceID: &engDeptID,
			bobID:   nil,
		},
		chains: map[uuid.UUID][]FolderAccessInfo{
			rootFolderID: {
				{
					FolderID: rootFolderID,
					OwnerID:  ownerID,
					Grants: []Grant{
						{DepartmentID: &engDeptID, CanRead: true, CanWrite: false},
					},
				},
			},
			childFolderID: {
				{
					FolderID: childFolderID,
					ParentID: &rootFolderID,
					OwnerID:  ownerID,
					Grants: []Grant{
						{UserID: &aliceID, CanRead: true, CanWrite: true},
					},
				},
				{
					FolderID: rootFolderID,
					OwnerID:  ownerID,
					Grants: []Grant{
						{DepartmentID: &engDeptID, CanRead: true, CanWrite: false},
					},
				},
			},
		},
	}

	ev := NewEvaluator(lookup)
	ctx := context.Background()

	// Admin has full access anywhere
	admin := &auth.Principal{UserID: adminID, Roles: []string{"admin"}}
	if err := ev.RequireFolder(ctx, admin, rootFolderID, ActionManage); err != nil {
		t.Fatalf("admin should have manage permission: %v", err)
	}

	// Owner has full access
	owner := &auth.Principal{UserID: ownerID, Roles: []string{"user"}}
	if err := ev.RequireFolder(ctx, owner, childFolderID, ActionDelete); err != nil {
		t.Fatalf("owner should have delete permission: %v", err)
	}

	// Alice inherits dept read on root, cannot write on root
	alice := &auth.Principal{UserID: aliceID, Roles: []string{"user"}}
	if err := ev.RequireFolder(ctx, alice, rootFolderID, ActionRead); err != nil {
		t.Fatalf("alice should have dept read on root: %v", err)
	}
	if err := ev.RequireFolder(ctx, alice, rootFolderID, ActionWrite); !errors.Is(err, ErrForbidden) {
		t.Fatalf("alice should NOT have write on root, got %v", err)
	}

	// Alice has explicit write on child, but not delete
	if err := ev.RequireFolder(ctx, alice, childFolderID, ActionWrite); err != nil {
		t.Fatalf("alice should have write on child: %v", err)
	}
	if err := ev.RequireFolder(ctx, alice, childFolderID, ActionDelete); !errors.Is(err, ErrForbidden) {
		t.Fatalf("alice should NOT have delete on child, got %v", err)
	}

	// Bob has no grants at all
	bob := &auth.Principal{UserID: bobID, Roles: []string{"user"}}
	if err := ev.RequireFolder(ctx, bob, childFolderID, ActionRead); !errors.Is(err, ErrForbidden) {
		t.Fatalf("bob should be forbidden, got %v", err)
	}
}

