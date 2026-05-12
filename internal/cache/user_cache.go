package cache

import (
	"sync"
	"time"

	"enterprise-sso-gateway/internal/model"
)

type UserCache struct {
	mu    sync.RWMutex
	ttl   time.Duration
	users map[string]entry
}

type entry struct {
	user      model.FeishuUser
	expiresAt time.Time
}

func NewUserCache(ttl time.Duration) *UserCache {
	return &UserCache{
		ttl:   ttl,
		users: make(map[string]entry),
	}
}

func (c *UserCache) Set(user model.FeishuUser) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.users[user.UserID] = entry{user: user, expiresAt: time.Now().Add(c.ttl)}
}

func (c *UserCache) Get(userID string) (model.FeishuUser, bool) {
	c.mu.RLock()
	item, ok := c.users[userID]
	c.mu.RUnlock()
	if !ok || time.Now().After(item.expiresAt) {
		if ok {
			c.Delete(userID)
		}
		return model.FeishuUser{}, false
	}
	return item.user, true
}

func (c *UserCache) Delete(userID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.users, userID)
}
