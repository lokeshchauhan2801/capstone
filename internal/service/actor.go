package service

import "github.com/lokeshchauhan2801/capstone/internal/model"

// Actor is the authenticated caller, taken from a verified access token.
type Actor struct {
	UserID uint
	Role   string
}

func (a Actor) IsAdmin() bool { return a.Role == model.RoleAdmin }

// IsStaff is true for staff and admins: admins can do everything staff can.
func (a Actor) IsStaff() bool { return a.Role == model.RoleStaff || a.Role == model.RoleAdmin }

func validRole(role string) bool {
	switch role {
	case model.RoleCustomer, model.RoleStaff, model.RoleAdmin:
		return true
	}
	return false
}
