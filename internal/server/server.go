package server

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/time/rate"

	"github.com/charlesng35/shellcn/internal/ai"
	aiconfig "github.com/charlesng35/shellcn/internal/ai/config"
	"github.com/charlesng35/shellcn/internal/ai/memory"
	"github.com/charlesng35/shellcn/internal/ai/modelreg"
	"github.com/charlesng35/shellcn/internal/audit"
	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/config"
	"github.com/charlesng35/shellcn/internal/extplugin"
	"github.com/charlesng35/shellcn/internal/livelease"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/pluginmarket"
	"github.com/charlesng35/shellcn/internal/pluginregistry"
	"github.com/charlesng35/shellcn/internal/policy"
	"github.com/charlesng35/shellcn/internal/recording"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/internal/telemetry"
	"github.com/charlesng35/shellcn/internal/transport"
	"github.com/charlesng35/shellcn/internal/version"
)

// Deps are the server's injected dependencies (wired once in cmd/server).
type Deps struct {
	// MaxUploadBytes overrides the per-request upload cap (plugin.MaxUploadBytes).
	MaxUploadBytes int64
	// LiveRecheckInterval overrides how often an open stream re-checks its
	// user's access (default one minute).
	LiveRecheckInterval time.Duration
	// LiveRecheckTimeout overrides how long one access recheck may wait on the
	// store in all (default 10 s); a single read gets a third of it.
	LiveRecheckTimeout time.Duration

	Plugins    *pluginregistry.Registry
	Store      *store.Store
	Sessions   *session.Manager
	Auth       auth.Authenticator
	SessionMgr *auth.SessionManager
	Tickets    *auth.TicketStore
	// ArtifactTickets guards public install-artifact fetches.
	ArtifactTickets *auth.TicketStore
	Policy          *policy.Enforcer
	Connector       *service.Connector
	Connections     *service.ConnectionService
	Credentials     *service.CredentialService
	Enrollments     *service.EnrollmentService
	Protocols       *service.ProtocolService
	// ExtPlugins is the out-of-tree plugin manager; nil when none are configured.
	ExtPlugins *extplugin.Manager
	// Market is the plugin registry client; nil when the marketplace is disabled.
	Market *pluginmarket.Service
	// PluginsDir is the configured external-plugin directory, surfaced read-only
	// to the admin UI; empty when external loading is disabled.
	PluginsDir        string
	Users             *service.UserService
	TwoFactor         *service.TwoFactorService
	Invitations       *service.InvitationService
	Tunnels           *transport.Registry
	Leases            livelease.LeaseRegistry
	Instance          livelease.InstanceRef
	Recordings        *service.RecordingService
	Recording         *recording.Engine
	RecordingMaxChunk int64
	// QueryHistory keeps each user's encrypted query history and saved queries.
	QueryHistory *service.QueryHistoryService
	// AI owns user providers and the env/config shared-AI provider.
	AI *aiconfig.Service
	// ModelRegistry resolves model context windows and live model lists.
	ModelRegistry *modelreg.Registry
	Audit         audit.Sink
	Metrics       *telemetry.Metrics
	Health        *telemetry.Health
	Logger        *slog.Logger
	// Version reports the running build and checks for a newer release.
	Version *version.Checker

	// StaticFS is the embedded web/dist; nil in dev mode.
	StaticFS fs.FS
	Dev      bool
	// AccessLog logs one structured line per API request.
	AccessLog bool
	// StreamMessageLimit caps one client message on a stream; zero or less
	// means DefaultStreamMessageLimit.
	StreamMessageLimit int64
	// TunnelMessageLimit caps one message from an agent tunnel; see
	// transport.TunnelMessageLimit for the default and floor.
	TunnelMessageLimit int64
	// AgentRevocationCheck is how often a live agent tunnel re-reads its
	// enrollment and closes itself once revoked (default 30 s). It covers the
	// tunnels other gateways hold, which a local rotation cannot reach.
	AgentRevocationCheck time.Duration
	// MetricsToken admits /metrics scrapes on the main listener that bear it;
	// without it the main listener refuses every scrape, and only the
	// dedicated metrics listener (MetricsHandler) serves them.
	MetricsToken string

	// ProxyAuth signs the proxy origin's one-time codes and sessions.
	ProxyAuth *auth.ProxyAuth
	// ProxyOrigin is the configured origin for proxied apps; nil serves them on
	// ProxyPort of the host the browser used for the app.
	ProxyOrigin *config.ProxyOrigin
	ProxyPort   string
	// PublicURL is the scheme and host browsers use for the app; nil derives
	// them from each request.
	PublicURL *url.URL
}

// Server wires the dependencies into a chi router.
type Server struct {
	deps         Deps
	router       chi.Router
	proxyRouter  chi.Router
	loginLimiter *rateLimiter
	loginLockout *loginLockout
	probeLimiter *rateLimiter
	testLimiter  *rateLimiter
	chat         *ai.Service
	aiTurns      *aiTurnRegistry
	exports      *exportJobs
	transfers    *transferJobs
	proxyAudit   *proxyAudit
	health       sync.Map
	shuttingDown atomic.Bool
	live         liveStreams
	// settingsGen counts, per connection, the saves that reset its sessions.
	settingsGen sync.Map
}

// BeginShutdown marks the server as going away, so streams that end while the
// process stops tell browsers to reconnect rather than reporting a failure.
// Register it with http.Server.RegisterOnShutdown.
func (s *Server) BeginShutdown() {
	s.shuttingDown.Store(true)
}

// FlushAudit writes the pending proxy audit summaries. Call it after the HTTP
// servers have shut down and before the store closes.
func (s *Server) FlushAudit() {
	s.proxyAudit.flushAll()
}

// New builds the server and its routes.
func New(d Deps) *Server {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	if d.Audit == nil {
		d.Audit = audit.Noop{}
	}
	// ~5 login attempts/min per IP with a small burst — generous for humans,
	// punishing for online password guessing.
	s := &Server{deps: d, loginLimiter: newRateLimiter(rate.Every(12*time.Second), 5), loginLockout: newLoginLockout(time.Now), probeLimiter: newRateLimiter(rate.Every(6*time.Second), 10), testLimiter: newRateLimiter(rate.Every(6*time.Second), 10), aiTurns: newAITurnRegistry(), exports: newExportJobs(), transfers: newTransferJobs()}

	s.proxyAudit = newProxyAudit(proxyAuditWindow, func(ctx context.Context, res resolved, params map[string]string) {
		s.auditEventParams(ctx, res, models.AuditAllowed, params, nil)
	})

	// Build chat here because it calls back into the server route invoker.
	if d.AI != nil {
		reg := d.ModelRegistry
		if reg == nil {
			reg = modelreg.New(modelreg.WithLogger(d.Logger))
		}
		d.AI.WithModels(reg)
		mem := memory.New(d.Store.AIConversations, d.Store.AIMessages)
		s.chat = ai.New(d.AI, d.AI.GlobalConfig(), d.Plugins, s, mem, reg)
	}

	s.router = s.routes()
	s.proxyRouter = s.proxyRoutes()
	return s
}

// Handler returns the app's HTTP handler. When the proxy origin shares this
// listener, requests for its host go to the proxy handler.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.isProxyOriginHost(r) {
			s.proxyRouter.ServeHTTP(w, r)
			return
		}
		s.router.ServeHTTP(w, r)
	})
}

func (s *Server) routes() chi.Router {
	r := chi.NewRouter()
	r.Use(telemetry.RequestIDMiddleware)
	r.Use(s.recoverPanics)
	r.Use(s.withRemoteAddr)
	if s.deps.AccessLog {
		r.Use(s.accessLog)
	}

	// Health is public; metrics on this listener need the scrape token.
	if s.deps.Health != nil {
		r.Get("/healthz", s.deps.Health.Handler())
	} else {
		r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	}
	if s.deps.Metrics != nil {
		r.With(s.requireMetricsToken).Handle("/metrics", s.deps.Metrics.Handler())
	}

	r.Route("/api", func(api chi.Router) {
		// Requests relayed from a peer instance carry the proxied app's own
		// headers; the proxy origin checks those itself.
		api.Use(crossOriginGuard(s.publicOrigins(), "/api/connections/{id}/proxy/"))
		// Login is public and rate-limited per IP.
		api.With(s.loginRateLimit, requireJSONBody).Post("/auth/login", s.handleLogin)
		api.With(s.loginRateLimit, requireJSONBody).Post("/auth/login/mfa", s.handleLoginMFA)

		// Agent connect authenticates with its enrollment token.
		if s.deps.Enrollments != nil && s.deps.Tunnels != nil {
			api.Get("/agent/connect", s.handleAgentConnect)
		}
		// Install-artifact fetch uses only its single-use signed ticket.
		if s.deps.Enrollments != nil && s.deps.ArtifactTickets != nil {
			api.Get("/connections/{id}/agent/enrollments/{enrollmentId}/artifacts/{kind}", s.handleFetchArtifact)
		}

		// Invitation acceptance is public (the invitee has no session yet).
		if s.deps.Invitations != nil {
			api.Get("/invitations/{token}", s.handleInvitationLookup)
			api.With(requireJSONBody).Post("/invitations/{token}/accept", s.handleAcceptInvitation)
		}

		api.Group(func(pr chi.Router) {
			pr.Use(s.requireAuth)
			pr.Use(s.markConnectionGone)
			pr.Post("/auth/logout", s.handleLogout)
			pr.Get("/auth/me", s.handleMe)
			pr.Get("/version", s.handleVersion)
			// Self-service account management (any authenticated user).
			pr.Put("/auth/me", s.handleUpdateProfile)
			pr.Post("/auth/me/password", s.handleChangePassword)

			// Two-factor authentication, self-service.
			if s.deps.TwoFactor != nil {
				pr.Post("/auth/totp/setup", s.handleTOTPSetup)
				pr.Post("/auth/totp/enable", s.handleTOTPEnable)
				pr.Post("/auth/totp/disable", s.handleTOTPDisable)
				pr.Post("/auth/totp/recovery-codes", s.handleTOTPRecoveryCodes)
				pr.Post("/auth/totp/remind", s.handleTOTPRemind)
			}

			pr.Get("/plugins", s.handleListPlugins)
			pr.Get("/plugins/{name}", s.handleGetPlugin)

			pr.Get("/connections", s.handleListConnections)
			pr.Get("/connection-folders", s.handleListConnectionFolders)
			pr.Get("/credentials", s.handleListCredentials)
			pr.Get("/credential-kinds", s.handleListCredentialKinds)

			if s.deps.Connections != nil {
				pr.Post("/connections", s.handleCreateConnection)
				pr.Post("/plugins/{name}/config/probe", s.handleProbeConfig)
				pr.Post("/connections/test", s.handleTestConnection)
				pr.Put("/connections/layout", s.handleSaveConnectionLayout)
				pr.Get("/connections/{id}", s.handleConnectionDetail)
				pr.Put("/connections/{id}", s.handleUpdateConnection)
				pr.Delete("/connections/{id}", s.handleDeleteConnection)
				pr.Post("/connections/{id}/duplicate", s.handleDuplicateConnection)
				pr.Put("/connections/{id}/favorite", s.handleSetConnectionFavorite)
				pr.Get("/connections/{id}/session", s.handleConnectionSessionStatus)
				pr.Post("/connections/{id}/session", s.handleKeepaliveConnectionSession)
				pr.Delete("/connections/{id}/session", s.handleDisconnectConnectionSession)
				pr.Post("/connections/{id}/session/trust", s.handleTrustConnectionIdentity)
				pr.Get("/connections/{id}/preferences", s.handleListPreferences)
				pr.Get("/connections/{id}/preferences/{key}", s.handleGetPreference)
				pr.Put("/connections/{id}/preferences/{key}", s.handlePutPreference)
				pr.Delete("/connections/{id}/preferences/{key}", s.handleDeletePreference)
				pr.Post("/connection-folders", s.handleCreateConnectionFolder)
				pr.Put("/connection-folders/{folderId}", s.handleUpdateConnectionFolder)
				pr.Delete("/connection-folders/{folderId}", s.handleDeleteConnectionFolder)
			}
			if s.deps.Credentials != nil {
				pr.Post("/credentials", s.handleCreateCredential)
				pr.Put("/credentials/{id}", s.handleUpdateCredential)
				pr.Delete("/credentials/{id}", s.handleDeleteCredential)
			}

			pr.Get("/audit/me", s.handleMyAudit)
			pr.Get("/audit/me/export", s.handleMyAuditExport)

			pr.Get("/me/preferences", s.handleListPreferences)
			pr.Get("/me/preferences/{key}", s.handleGetPreference)
			pr.Put("/me/preferences/{key}", s.handlePutPreference)
			pr.Delete("/me/preferences/{key}", s.handleDeletePreference)

			// AI exposes shared status plus owner-scoped provider CRUD.
			if s.deps.AI != nil {
				pr.Get("/ai/global", s.handleAIGlobal)
				pr.Get("/me/ai/config", s.handleListAIProviders)
				pr.Post("/me/ai/config", s.handleCreateAIProvider)
				pr.Post("/me/ai/models", s.handlePreviewAIProviderModels)
				pr.Post("/me/ai/test", s.handleTestAIProviderDraft)
				pr.Put("/me/ai/config/{id}", s.handleUpdateAIProvider)
				pr.Delete("/me/ai/config/{id}", s.handleDeleteAIProvider)
				pr.Get("/me/ai/config/{id}/models", s.handleAIProviderModels)
				pr.Post("/me/ai/config/{id}/test", s.handleTestAIProvider)
				if s.deps.Connections != nil {
					pr.Post("/connections/{id}/ai/turns", s.handleAITurn)
					pr.Post("/connections/{id}/ai/turns/{turnID}/control", s.handleAITurnControl)
					pr.Get("/connections/{id}/ai/conversations", s.handleListConversations)
					pr.Post("/connections/{id}/ai/conversations", s.handleCreateConversation)
					pr.Get("/connections/{id}/ai/conversations/{cid}", s.handleGetConversation)
					pr.Get("/connections/{id}/ai/conversations/{cid}/messages", s.handleConversationMessages)
					pr.Put("/connections/{id}/ai/conversations/{cid}", s.handleRenameConversation)
					pr.Delete("/connections/{id}/ai/conversations/{cid}", s.handleDeleteConversation)
				}
			}
			if s.deps.QueryHistory != nil {
				pr.Get("/connections/{id}/query-history", s.handleListQueryHistory)
				pr.Post("/connections/{id}/query-history", s.handleRecordQueryHistory)
				pr.Delete("/connections/{id}/query-history", s.handleClearQueryHistory)
				pr.Delete("/connections/{id}/query-history/{entryId}", s.handleDeleteQueryHistory)
				pr.Get("/connections/{id}/saved-queries", s.handleListSavedQueries)
				pr.Post("/connections/{id}/saved-queries", s.handleCreateSavedQuery)
				pr.Put("/connections/{id}/saved-queries/{queryId}", s.handleUpdateSavedQuery)
				pr.Delete("/connections/{id}/saved-queries/{queryId}", s.handleDeleteSavedQuery)
			}
			if s.deps.Connections != nil {
				pr.Get("/connections/{id}/grants", s.handleListConnectionGrants)
				pr.Post("/connections/{id}/grants", s.handleCreateConnectionGrant)
				pr.Delete("/connections/{id}/grants/{grantId}", s.handleDeleteConnectionGrant)
			}
			if s.deps.Credentials != nil {
				pr.Get("/credentials/{id}/grants", s.handleListCredentialGrants)
				pr.Post("/credentials/{id}/grants", s.handleCreateCredentialGrant)
				pr.Delete("/credentials/{id}/grants/{grantId}", s.handleDeleteCredentialGrant)
			}

			if s.deps.Recordings != nil {
				pr.Get("/recordings", s.handleListRecordings)
				pr.Get("/recordings/{id}", s.handleGetRecording)
				pr.Get("/recordings/{id}/content", s.handleRecordingContent)
				pr.Head("/recordings/{id}/content", s.handleRecordingContent)
				pr.Delete("/recordings/{id}", s.handleDeleteRecording)
				if s.deps.Connections != nil {
					pr.Get("/connections/{id}/recordings", s.handleListConnectionRecordings)
				}
				if s.deps.Recording != nil {
					pr.Post("/connections/{id}/recordings/control", s.handleManualRecordingControl)
					pr.Post("/connections/{id}/recordings/desktop", s.handleStartDesktopRecording)
					pr.Post("/recordings/{id}/chunks", s.handleUploadChunk)
					pr.Post("/recordings/{id}/finalize", s.handleFinalizeRecording)
					pr.Post("/recordings/{id}/abort", s.handleAbortRecording)
				}
			}

			pr.Post("/connections/{id}/tickets", s.handleMintTicket)
			pr.Post("/connections/{id}/downloads", s.handleMintDownload)
			pr.Get("/connections/{id}/downloads", s.handleDownload)
			pr.Post("/connections/{id}/exports", s.handleMintExport)
			pr.Get("/connections/{id}/exports", s.handleExport)
			pr.Get("/connections/{id}/exports/{exportID}", s.handleExportStatus)
			pr.Delete("/connections/{id}/exports/{exportID}", s.handleCancelExport)
			pr.Post("/transfers", s.handleStartTransfer)
			pr.Get("/transfers/{transferID}", s.handleTransferStatus)
			pr.Delete("/transfers/{transferID}", s.handleCancelTransfer)
			if s.deps.Enrollments != nil {
				pr.Post("/connections/{id}/agent/enrollments", s.handleCreateEnrollment)
				pr.Get("/connections/{id}/agent/state", s.handleAgentState)
			}

			// Admin-only: user/role + invitation management.
			if s.deps.Users != nil {
				pr.Group(func(ar chi.Router) {
					ar.Use(s.requireAdmin)
					ar.Get("/admin/users", s.handleAdminListUsers)
					ar.Get("/admin/users/search", s.handleSearchUsers)
					ar.Post("/admin/users", s.handleAdminCreateUser)
					ar.Get("/admin/users/{id}", s.handleAdminGetUser)
					ar.Put("/admin/users/{id}", s.handleAdminUpdateUser)
					ar.Post("/admin/users/{id}/activate", s.handleAdminActivateUser)
					ar.Post("/admin/users/{id}/deactivate", s.handleAdminDeactivateUser)
					ar.Post("/admin/users/{id}/reset-2fa", s.handleAdminResetTwoFactor)
					ar.Post("/admin/users/{id}/unlock-login", s.handleAdminUnlockLogin)
					ar.Get("/admin/users/{id}/audit", s.handleAdminUserAudit)
					ar.Get("/admin/users/{id}/audit/export", s.handleAdminUserAuditExport)
					ar.Get("/admin/users/{id}/connections", s.handleAdminUserConnections)
					if s.deps.Invitations != nil {
						ar.Get("/admin/email", s.handleAdminEmailStatus)
						ar.Get("/admin/invitations", s.handleAdminListInvitations)
						ar.Post("/admin/invitations", s.handleAdminCreateInvitation)
						ar.Delete("/admin/invitations/{id}", s.handleAdminRevokeInvitation)
					}
					if s.deps.Protocols != nil {
						ar.Get("/admin/protocols", s.handleAdminListProtocols)
						ar.Put("/admin/protocols/{name}", s.handleAdminSetProtocolAvailability)
						ar.Get("/admin/market", s.handleAdminMarketList)
						ar.Post("/admin/market/{name}/install", s.handleAdminMarketInstall)
						ar.Delete("/admin/market/{name}", s.handleAdminMarketUninstall)
					}
				})
			}
			pr.HandleFunc("/connections/{id}/x/{routeID}", s.handleRoute)
			pr.Post("/connections/{id}/proxy-session", s.handleProxySession)
		})

		api.With(requireLeaseForward, s.requireProxySession).HandleFunc("/connections/{id}/proxy/*", s.handleConnectionProxy)
	})

	// SPA: serve the embedded UI with history fallback (API already matched above).
	if !s.deps.Dev && s.deps.StaticFS != nil {
		r.NotFound(s.spaHandler())
	}
	return r
}
