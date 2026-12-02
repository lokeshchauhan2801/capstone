package service

import (
	"context"

	"github.com/lokeshchauhan2801/capstone/internal/model"
)

type UserService struct {
	users UserRepository
}

func NewUserService(users UserRepository) *UserService {
	return &UserService{users: users}
}

// Me returns the caller's own account.
func (s *UserService) Me(ctx context.Context, actor Actor) (model.User, error) {
	return s.users.GetByID(ctx, actor.UserID)
}

// List returns every user. Only admins reach it.
func (s *UserService) List(ctx context.Context) ([]model.User, error) {
	return s.users.List(ctx)
}

// ChangeRole sets a user's role. Only admins reach it (RequireRole); an
// admin cannot change their own role, so the last admin cannot lock
// everyone out by accident.
func (s *UserService) ChangeRole(ctx context.Context, actor Actor, userID uint, role string) (model.User, error) {
	if !validRole(role) {
		return model.User{}, ErrInvalidRole
	}
	if userID == actor.UserID {
		return model.User{}, ErrOwnRole
	}
	return s.users.UpdateRole(ctx, userID, role)
}
