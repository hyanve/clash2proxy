package repo

import (
	"context"

	"clash2proxy/internal/model"
)

// Repository defines the persistence contract so SQLite can be swapped for PostgreSQL later.
type Repository interface {
	Close() error

	// Admin & Setup
	CountAdminUsers(ctx context.Context) (int, error)
	CreateAdminUser(ctx context.Context, user *model.AdminUser) error
	GetAdminUserByUsername(ctx context.Context, username string) (*model.AdminUser, error)
	UpdateAdminPassword(ctx context.Context, id int64, passwordHash string) error

	// System Settings
	GetSettings(ctx context.Context) (model.SystemSettings, error)
	SaveSettings(ctx context.Context, s model.SystemSettings) error

	// Subscriptions
	ListSubscriptions(ctx context.Context) ([]model.Subscription, error)
	GetSubscription(ctx context.Context, id int64) (*model.Subscription, error)
	CreateSubscription(ctx context.Context, sub *model.Subscription) error
	UpdateSubscription(ctx context.Context, sub *model.Subscription) error
	DeleteSubscription(ctx context.Context, id int64) error

	// Nodes
	ListNodes(ctx context.Context) ([]model.Node, error)
	ListNodesBySubscription(ctx context.Context, subID int64) ([]model.Node, error)
	GetNode(ctx context.Context, id int64) (*model.Node, error)
	UpsertNode(ctx context.Context, node *model.Node) error
	UpdateNodeMeta(ctx context.Context, id int64, enabled bool, manualRegion string) error
	UpdateNodeProbeResult(ctx context.Context, node *model.Node) error
	AddNodeTraffic(ctx context.Context, nodeID int64, txBytes, rxBytes int64) error
	DeleteNode(ctx context.Context, id int64) error
	DeleteNodesNotInFingerprints(ctx context.Context, subID int64, keep []string) (int64, error)

	// Node Pools
	ListNodePools(ctx context.Context) ([]model.NodePool, error)
	GetNodePool(ctx context.Context, id int64) (*model.NodePool, error)
	CreateNodePool(ctx context.Context, pool *model.NodePool) error
	UpdateNodePool(ctx context.Context, pool *model.NodePool) error
	DeleteNodePool(ctx context.Context, id int64) error

	// Proxy Accounts
	ListProxyAccounts(ctx context.Context) ([]model.ProxyAccount, error)
	GetProxyAccount(ctx context.Context, id int64) (*model.ProxyAccount, error)
	GetProxyAccountByUsername(ctx context.Context, username string) (*model.ProxyAccount, error)
	CreateProxyAccount(ctx context.Context, acc *model.ProxyAccount) error
	UpdateProxyAccount(ctx context.Context, acc *model.ProxyAccount) error
	AddAccountTraffic(ctx context.Context, accountID int64, deltaBytes int64) error
	DeleteProxyAccount(ctx context.Context, id int64) error

	// Proxy Listeners
	ListProxyListeners(ctx context.Context) ([]model.ProxyListener, error)
	GetProxyListener(ctx context.Context, id int64) (*model.ProxyListener, error)
	CreateProxyListener(ctx context.Context, l *model.ProxyListener) error
	UpdateProxyListener(ctx context.Context, l *model.ProxyListener) error
	DeleteProxyListener(ctx context.Context, id int64) error

	// Blacklist Rules
	ListBlacklistRules(ctx context.Context) ([]model.BlacklistRule, error)
	CreateBlacklistRule(ctx context.Context, r *model.BlacklistRule) error
	UpdateBlacklistRule(ctx context.Context, r *model.BlacklistRule) error
	DeleteBlacklistRule(ctx context.Context, id int64) error
}
