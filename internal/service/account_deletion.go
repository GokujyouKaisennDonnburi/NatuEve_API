package service

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"

	"github.com/GokujyouKaisennDonnburi/NatuEve_API/internal/repository"
)

// AccountDeletionService は、削除されたアカウントの個人情報を消す（ADR-0061）。
type AccountDeletionService struct {
	repo repository.AccountDeletionRepository
}

// NewAccountDeletionService は AccountDeletionService を生成する。
func NewAccountDeletionService(repo repository.AccountDeletionRepository) *AccountDeletionService {
	return &AccountDeletionService{repo: repo}
}

// HandleUserDeleted は userID の個人情報を消す。同じ ID で何度呼んでもよい。
//
// Auth は複数のプロダクトで共有しているため、NatuEve にプロフィールが無いユーザーの ID も届く。
// その場合は何もせず nil を返す。
func (s *AccountDeletionService) HandleUserDeleted(ctx context.Context, userID uuid.UUID) error {
	err := s.repo.Anonymize(ctx, userID)
	if errors.Is(err, repository.ErrProfileNotFound) {
		slog.Info("削除されたユーザーのプロフィールが無いため、何もしません", slog.String("user_id", userID.String()))
		return nil
	}
	if err != nil {
		return err
	}
	slog.Info("削除されたユーザーの個人情報を消しました", slog.String("user_id", userID.String()))
	return nil
}
