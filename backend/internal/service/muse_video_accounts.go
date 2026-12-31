package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// SelectMuseVideoAccount picks one schedulable Muse-platform account from the
// caller's group. Both Muse account types live in the same platform; the
// provider selects API-key accounts (Meta Model API) or subscription accounts
// (muse.ai via the muse2api sidecar).
func (s *OpenAIGatewayService) SelectMuseVideoAccount(ctx context.Context, groupID *int64, provider string) (*Account, error) {
	if s == nil || s.accountRepo == nil {
		return nil, fmt.Errorf("Muse video account repository is unavailable")
	}
	var accounts []Account
	var err error
	if groupID != nil {
		accounts, err = s.accountRepo.ListSchedulableByGroupIDAndPlatform(ctx, *groupID, PlatformMuse)
	} else {
		accounts, err = s.accountRepo.ListSchedulableUngroupedByPlatform(ctx, PlatformMuse)
	}
	if err != nil {
		return nil, err
	}
	wantedType := AccountTypeAPIKey
	if provider == VideoGenerationProviderMuseSubscription {
		wantedType = AccountTypeMuseSubscription
	}
	eligible := make([]Account, 0, len(accounts))
	for _, account := range accounts {
		if account.Type != wantedType {
			continue
		}
		if provider == VideoGenerationProviderMetaAPI && strings.TrimSpace(account.GetCredential("api_key")) == "" {
			continue
		}
		if provider == VideoGenerationProviderMuseSubscription && strings.TrimSpace(account.GetCredential("muse2api_account_id")) == "" {
			continue
		}
		eligible = append(eligible, account)
	}
	if len(eligible) == 0 {
		return nil, fmt.Errorf("Muse video has no schedulable %s account in the selected group", provider)
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		if eligible[i].Priority != eligible[j].Priority {
			return eligible[i].Priority > eligible[j].Priority
		}
		left, right := eligible[i].LastUsedAt, eligible[j].LastUsedAt
		if left == nil {
			return right != nil
		}
		if right == nil {
			return false
		}
		return left.Before(*right)
	})
	selected := eligible[0]
	_ = s.accountRepo.UpdateLastUsed(ctx, selected.ID)
	return &selected, nil
}

// GetAccountByIDForMuse is a narrow read used by status/content polling to
// recover the account that was stored on the history row while the task ran.
func (s *OpenAIGatewayService) GetAccountByIDForMuse(ctx context.Context, id int64) (*Account, error) {
	if s == nil || s.accountRepo == nil {
		return nil, fmt.Errorf("Muse video account repository is unavailable")
	}
	return s.accountRepo.GetByID(ctx, id)
}
