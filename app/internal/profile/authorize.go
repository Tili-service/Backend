package profile

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"tili/app/internal/token"
)

var (
	ErrForbidden      = errors.New("insufficient permissions for this profile")
	ErrOwnLevelChange = errors.New("you cannot change your own access level")
	ErrInvalidLevel   = errors.New("invalid access level")
)

// Actor is the profile making the request, as read from its ProfileToken.
type Actor struct {
	ProfileID uuid.UUID
	StoreID   uuid.UUID
	Level     int
}

func actorFromContext(c *gin.Context) (Actor, bool) {
	profileID, err := uuid.Parse(c.GetString("profileID"))
	if err != nil {
		return Actor{}, false
	}
	storeID, err := uuid.Parse(c.GetString("storeID"))
	if err != nil {
		return Actor{}, false
	}
	level := c.GetInt("accessLevel")
	if !validLevel(level) {
		return Actor{}, false
	}
	return Actor{ProfileID: profileID, StoreID: storeID, Level: level}, true
}

func validLevel(level int) bool {
	return level >= int(token.SuperAdmin) && level <= int(token.UserLevel)
}

// A lower level means more rights: an actor may only grant or manage a level
// equal to or below its own.
func (a Actor) canAssign(level int) bool {
	return level >= a.Level
}

func (s *Service) AuthorizeCreate(actor Actor, level int) error {
	if level == 0 {
		level = int(token.UserLevel)
	}
	if !validLevel(level) {
		return ErrInvalidLevel
	}
	if !actor.canAssign(level) {
		return ErrForbidden
	}
	return nil
}

// AuthorizeChange checks that the actor may modify, deactivate, reset or
// delete the target profile, and optionally set it to newLevel.
func (s *Service) AuthorizeChange(ctx context.Context, actor Actor, targetID uuid.UUID, newLevel *int) error {
	target, err := s.repo.FindByID(ctx, targetID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrProfileNotFound
		}
		return err
	}
	if target.StoreID != actor.StoreID {
		return ErrProfileNotFound
	}
	if !actor.canAssign(target.LevelAccess) {
		return ErrForbidden
	}
	if newLevel == nil || *newLevel == target.LevelAccess {
		return nil
	}
	if target.ProfileID == actor.ProfileID {
		return ErrOwnLevelChange
	}
	if !validLevel(*newLevel) {
		return ErrInvalidLevel
	}
	if !actor.canAssign(*newLevel) {
		return ErrForbidden
	}
	return nil
}

func writeAuthError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrProfileNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "profile not found"})
	case errors.Is(err, ErrInvalidLevel):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, ErrForbidden), errors.Is(err, ErrOwnLevelChange):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}
