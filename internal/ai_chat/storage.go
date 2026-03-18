package aichat

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const sessionKeyPrefix = "eldercare:ai-chat:session:"

type RedisSessionStore struct {
	client *redis.Client
}

func NewRedisSessionStore(client *redis.Client) *RedisSessionStore {
	return &RedisSessionStore{client: client}
}

func (s *RedisSessionStore) GetHistory(ctx context.Context, userID, sessionID string) ([]Message, error) {
	raw, err := s.client.Get(ctx, sessionKey(userID, sessionID)).Result()
	if err == redis.Nil || raw == "" {
		return []Message{}, nil
	}
	if err != nil {
		return nil, err
	}

	var messages []Message
	if err := json.Unmarshal([]byte(raw), &messages); err != nil {
		return nil, err
	}
	return messages, nil
}

func (s *RedisSessionStore) SaveHistory(ctx context.Context, userID, sessionID string, messages []Message, ttl time.Duration) error {
	data, err := json.Marshal(messages)
	if err != nil {
		return err
	}
	return s.client.Set(ctx, sessionKey(userID, sessionID), data, ttl).Err()
}

func (s *RedisSessionStore) ClearSession(ctx context.Context, userID, sessionID string) error {
	return s.client.Del(ctx, sessionKey(userID, sessionID)).Err()
}

type MemorySessionStore struct {
	mu       sync.RWMutex
	sessions map[string]memorySession
}

type memorySession struct {
	Messages  []Message
	ExpiresAt time.Time
}

func NewMemorySessionStore() *MemorySessionStore {
	return &MemorySessionStore{sessions: map[string]memorySession{}}
}

func (s *MemorySessionStore) GetHistory(_ context.Context, userID, sessionID string) ([]Message, error) {
	s.mu.RLock()
	session, ok := s.sessions[sessionKey(userID, sessionID)]
	s.mu.RUnlock()
	if !ok || time.Now().After(session.ExpiresAt) {
		return []Message{}, nil
	}
	return append([]Message(nil), session.Messages...), nil
}

func (s *MemorySessionStore) SaveHistory(_ context.Context, userID, sessionID string, messages []Message, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[sessionKey(userID, sessionID)] = memorySession{
		Messages:  append([]Message(nil), messages...),
		ExpiresAt: time.Now().Add(ttl),
	}
	return nil
}

func (s *MemorySessionStore) ClearSession(_ context.Context, userID, sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, sessionKey(userID, sessionID))
	return nil
}

func sessionKey(userID, sessionID string) string {
	return sessionKeyPrefix + userID + ":" + sessionID
}
