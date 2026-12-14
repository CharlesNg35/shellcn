package service

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/pluginregistry"
	"github.com/charlesng35/shellcn/internal/secrets"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// ConnectionService owns connection config validation, secret encryption, and
// write-only secret update semantics.
type ConnectionService struct {
	conns   store.ConnectionStore
	plugins *pluginregistry.Registry
	creds   *CredentialService
	vault   secrets.SecretStore
}

func NewConnectionService(conns store.ConnectionStore, plugins *pluginregistry.Registry, creds *CredentialService, vault secrets.SecretStore) *ConnectionService {
	return &ConnectionService{conns: conns, plugins: plugins, creds: creds, vault: vault}
}

// ConnectionInput is a create/update request.
type ConnectionInput struct {
	Name      string
	Protocol  string
	Transport string
	Config    map[string]any
	ActorID   string
	// PreserveCredentials names credential_ref fields whose existing stored
	// credential ID must be kept because the editor cannot read that credential.
	PreserveCredentials []string
	// Recording is the per-class policy (class -> disabled|manual|auto). A nil map
	// on update preserves the stored policy; on create it means recording is off.
	Recording map[string]string
	// AIMode gates the AI agent (disabled|read_only|read_write); AIAllowDestructive
	// is honored only with read_write. AIAutoApprove bypasses the assistant
	// confirmation prompt for routes already allowed by the mode.
	AIMode             models.AIMode
	AIAllowDestructive bool
	AIAutoApprove      bool
	Environment        models.Environment
}

func validateEnvironment(env models.Environment) error {
	if !env.Valid() {
		return fmt.Errorf("%w: invalid environment %q", plugin.ErrInvalidInput, env)
	}
	return nil
}

// normalizeAIMode clears mutation options unless the mode is read_write.
func normalizeAIMode(mode models.AIMode, allowDestructive, autoApprove bool) (models.AIMode, bool, bool, error) {
	switch mode {
	case "", models.AIModeDisabled, models.AIModeReadOnly:
		return mode, false, false, nil
	case models.AIModeReadWrite:
		return mode, allowDestructive, autoApprove, nil
	default:
		return "", false, false, fmt.Errorf("%w: invalid ai mode %q", plugin.ErrInvalidInput, mode)
	}
}

// ConnectionFolderInput is a sidebar folder create/update request.
type ConnectionFolderInput struct {
	Name     string
	Color    string
	ParentID string
}

// ConnectionFolderDTO is the client-facing folder record.
type ConnectionFolderDTO struct {
	ID        string `json:"id"`
	ParentID  string `json:"parentId,omitempty"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	SortOrder int    `json:"sortOrder"`
}

// ConnectionPlacementInput is one row of the user's sidebar layout.
type ConnectionPlacementInput struct {
	ConnectionID string `json:"connectionId"`
	FolderID     string `json:"folderId"`
	SortOrder    int    `json:"sortOrder"`
}

// ConnectionFolderOrderInput is one sidebar folder position.
type ConnectionFolderOrderInput struct {
	FolderID  string `json:"folderId"`
	ParentID  string `json:"parentId"`
	SortOrder int    `json:"sortOrder"`
}

// ConnectionDetail is the client edit/detail view; it never carries secret values.
type ConnectionDetail struct {
	ID                 string                        `json:"id"`
	Name               string                        `json:"name"`
	Protocol           string                        `json:"protocol"`
	Transport          string                        `json:"transport"`
	OwnerID            string                        `json:"ownerId"`
	Config             map[string]any                `json:"config"`
	Secrets            map[string]string             `json:"secrets"`
	Credentials        map[string]CredentialRefState `json:"credentials,omitempty"`
	Recording          map[string]string             `json:"recording"`
	AIMode             models.AIMode                 `json:"aiMode"`
	AIAllowDestructive bool                          `json:"aiAllowDestructive"`
	AIAutoApprove      bool                          `json:"aiAutoApprove"`
	Environment        models.Environment            `json:"environment"`
}

type CredentialRefState struct {
	State    string                    `json:"state"`
	Readable bool                      `json:"readable"`
	Summary  *models.CredentialSummary `json:"summary,omitempty"`
	// Summaries and Hidden describe a field that holds several credentials:
	// the ones the viewer may read, and how many others it keeps.
	Summaries []models.CredentialSummary `json:"summaries,omitempty"`
	Hidden    int                        `json:"hidden,omitempty"`
}

// secretPlaceholder stands in for a retained (untouched) secret while validating
// an update, so a required secret field does not fail when left blank.
const secretPlaceholder = "\x00kept\x00"

var folderColors = map[string]bool{
	"slate":   true,
	"blue":    true,
	"teal":    true,
	"emerald": true,
	"amber":   true,
	"rose":    true,
	"violet":  true,
	"cyan":    true,
}

const defaultFolderColor = "slate"

// Create validates, encrypts inline secrets, and persists a new connection.
func (s *ConnectionService) Create(ctx context.Context, ownerID string, in ConnectionInput) (models.Connection, error) {
	conn, err := s.draftNew(ctx, ownerID, in)
	if err != nil {
		return models.Connection{}, err
	}
	if err := s.conns.Create(ctx, &conn); err != nil {
		return models.Connection{}, err
	}
	return conn, nil
}

// Draft validates in exactly as Create (existing nil) or Update would and
// returns the resulting connection without storing it, e.g. to test it.
func (s *ConnectionService) Draft(ctx context.Context, ownerID string, existing *models.Connection, in ConnectionInput) (models.Connection, error) {
	if existing != nil {
		return s.draftUpdate(ctx, *existing, in)
	}
	return s.draftNew(ctx, ownerID, in)
}

func (s *ConnectionService) draftNew(ctx context.Context, ownerID string, in ConnectionInput) (models.Connection, error) {
	m, ok := s.plugins.Manifest(in.Protocol)
	if !ok {
		return models.Connection{}, fmt.Errorf("%w: unknown protocol %q", plugin.ErrInvalidInput, in.Protocol)
	}
	transport, err := resolveTransport(m, in.Transport)
	if err != nil {
		return models.Connection{}, err
	}
	if strings.TrimSpace(in.Name) == "" {
		return models.Connection{}, fmt.Errorf("%w: name is required", plugin.ErrInvalidInput)
	}
	context := connectionSchemaContext(in.Protocol, transport)
	configWithDefaults := m.Config.ValuesWithDefaults(in.Config)
	if err := m.Config.ValidateValuesWithContext(configWithDefaults, nil, context); err != nil {
		return models.Connection{}, err
	}
	visibleConfig := m.Config.VisibleValues(configWithDefaults, context)
	if err := s.checkPluginConfig(ctx, m.Name, visibleConfig); err != nil {
		return models.Connection{}, err
	}
	actorID := in.ActorID
	if actorID == "" {
		actorID = ownerID
	}
	if err := s.checkCredentialRefs(ctx, actorID, in.Protocol, m.Config, visibleConfig); err != nil {
		return models.Connection{}, err
	}
	recording, err := resolveRecordingPolicy(m, in.Recording, nil)
	if err != nil {
		return models.Connection{}, err
	}
	aiMode, aiAllowDestructive, aiAutoApprove, err := normalizeAIMode(in.AIMode, in.AIAllowDestructive, in.AIAutoApprove)
	if err != nil {
		return models.Connection{}, err
	}
	if err := validateEnvironment(in.Environment); err != nil {
		return models.Connection{}, err
	}

	config, plain := splitSecrets(m.Config, visibleConfig)
	enc, err := secrets.EncryptMap(ctx, s.vault, plain)
	if err != nil {
		return models.Connection{}, fmt.Errorf("encrypt secrets: %w", err)
	}

	now := time.Now()
	conn := models.Connection{
		ID:                 uuid.NewString(),
		Name:               in.Name,
		Protocol:           in.Protocol,
		OwnerID:            ownerID,
		Transport:          transport,
		Config:             config,
		Secrets:            enc,
		Recording:          recording,
		AIMode:             aiMode,
		AIAllowDestructive: aiAllowDestructive,
		AIAutoApprove:      aiAutoApprove,
		Environment:        in.Environment,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	return conn, nil
}

// Update re-validates and persists connection changes. Blank secrets keep the
// stored ciphertext.
func (s *ConnectionService) Update(ctx context.Context, existing models.Connection, in ConnectionInput) (models.Connection, error) {
	updated, err := s.draftUpdate(ctx, existing, in)
	if err != nil {
		return models.Connection{}, err
	}
	if err := s.conns.Update(ctx, &updated); err != nil {
		return models.Connection{}, err
	}
	return updated, nil
}

func (s *ConnectionService) draftUpdate(ctx context.Context, existing models.Connection, in ConnectionInput) (models.Connection, error) {
	m, ok := s.plugins.Manifest(existing.Protocol)
	if !ok {
		return models.Connection{}, fmt.Errorf("%w: unknown protocol %q", plugin.ErrInvalidInput, existing.Protocol)
	}
	transport, err := resolveTransport(m, in.Transport)
	if err != nil {
		return models.Connection{}, err
	}
	if strings.TrimSpace(in.Name) == "" {
		return models.Connection{}, fmt.Errorf("%w: name is required", plugin.ErrInvalidInput)
	}

	context := connectionSchemaContext(existing.Protocol, transport)
	actorID := in.ActorID
	if actorID == "" {
		actorID = existing.OwnerID
	}
	mergedConfig, err := s.mergePreservedCredentialRefs(ctx, actorID, existing, m.Config, in)
	if err != nil {
		return models.Connection{}, err
	}
	mergedConfig = m.Config.ValuesWithDefaults(mergedConfig)
	// Validate against a view where retained secrets count as present.
	validateView := map[string]any{}
	maps.Copy(validateView, mergedConfig)
	for _, key := range secretKeys(m.Config) {
		if isBlank(validateView[key]) && len(existing.Secrets[key]) > 0 {
			validateView[key] = secretPlaceholder
		}
	}
	if err := m.Config.ValidateValuesWithContext(validateView, nil, context); err != nil {
		return models.Connection{}, err
	}
	visibleConfig := m.Config.VisibleValues(mergedConfig, context)
	if err := s.checkPluginConfig(ctx, m.Name, visibleConfig); err != nil {
		return models.Connection{}, err
	}
	if err := s.checkCredentialRefsForUpdate(ctx, actorID, existing, m.Config, visibleConfig, in.PreserveCredentials); err != nil {
		return models.Connection{}, err
	}
	recording, err := resolveRecordingPolicy(m, in.Recording, existing.Recording)
	if err != nil {
		return models.Connection{}, err
	}
	aiMode, aiAllowDestructive, aiAutoApprove, err := normalizeAIMode(in.AIMode, in.AIAllowDestructive, in.AIAutoApprove)
	if err != nil {
		return models.Connection{}, err
	}
	if err := validateEnvironment(in.Environment); err != nil {
		return models.Connection{}, err
	}

	config, plain := splitSecrets(m.Config, visibleConfig)
	enc := map[string][]byte{}
	for _, key := range m.Config.VisibleSecretKeys(validateView, context) {
		if v, ok := plain[key]; ok {
			ct, err := s.vault.Encrypt(ctx, []byte(v))
			if err != nil {
				return models.Connection{}, fmt.Errorf("encrypt secrets: %w", err)
			}
			enc[key] = ct
		} else if prev, ok := existing.Secrets[key]; ok {
			enc[key] = prev
		}
	}

	existing.Name = in.Name
	existing.Transport = transport
	existing.Config = config
	existing.Secrets = enc
	existing.Recording = recording
	existing.AIMode = aiMode
	existing.AIAllowDestructive = aiAllowDestructive
	existing.AIAutoApprove = aiAutoApprove
	existing.Environment = in.Environment
	existing.UpdatedAt = time.Now()
	return existing, nil
}

func (s *ConnectionService) Delete(ctx context.Context, id string) error {
	return s.conns.Delete(ctx, id)
}

// CreateFolder creates one user-owned sidebar folder.
func (s *ConnectionService) CreateFolder(ctx context.Context, folders store.ConnectionFolderStore, userID string, in ConnectionFolderInput) (models.ConnectionFolder, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return models.ConnectionFolder{}, fmt.Errorf("%w: folder name is required", plugin.ErrInvalidInput)
	}
	color, err := resolveFolderColor(in.Color)
	if err != nil {
		return models.ConnectionFolder{}, err
	}
	existing, err := folders.ListByUser(ctx, userID)
	if err != nil {
		return models.ConnectionFolder{}, err
	}
	if in.ParentID != "" && !folderExists(existing, in.ParentID) {
		return models.ConnectionFolder{}, fmt.Errorf("%w: unknown parent folder %q", plugin.ErrInvalidInput, in.ParentID)
	}
	now := time.Now()
	folder := models.ConnectionFolder{
		ID: uuid.NewString(), UserID: userID, Name: name, Color: color,
		ParentID: in.ParentID, SortOrder: nextFolderOrder(existing, in.ParentID), CreatedAt: now, UpdatedAt: now,
	}
	if err := folders.Create(ctx, &folder); err != nil {
		return models.ConnectionFolder{}, err
	}
	return folder, nil
}

// UpdateFolder updates a user-owned sidebar folder.
func (s *ConnectionService) UpdateFolder(ctx context.Context, folders store.ConnectionFolderStore, existing models.ConnectionFolder, in ConnectionFolderInput) (models.ConnectionFolder, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return models.ConnectionFolder{}, fmt.Errorf("%w: folder name is required", plugin.ErrInvalidInput)
	}
	color, err := resolveFolderColor(in.Color)
	if err != nil {
		return models.ConnectionFolder{}, err
	}
	existing.Name = name
	existing.Color = color
	existing.UpdatedAt = time.Now()
	if err := folders.Update(ctx, &existing); err != nil {
		return models.ConnectionFolder{}, err
	}
	return existing, nil
}

// FolderDTO projects a folder for the browser.
func FolderDTO(f models.ConnectionFolder) ConnectionFolderDTO {
	return ConnectionFolderDTO{ID: f.ID, ParentID: f.ParentID, Name: f.Name, Color: f.Color, SortOrder: f.SortOrder}
}

// SaveConnectionLayout validates and persists a user's connection placements.
func SaveConnectionLayout(ctx context.Context, placements store.ConnectionPlacementStore, userID string, accessible map[string]bool, folders map[string]bool, in []ConnectionPlacementInput) error {
	seen := map[string]bool{}
	now := time.Now()
	for _, item := range in {
		if !accessible[item.ConnectionID] {
			return fmt.Errorf("%w: connection %q is not accessible", plugin.ErrForbidden, item.ConnectionID)
		}
		if seen[item.ConnectionID] {
			return fmt.Errorf("%w: duplicate connection %q", plugin.ErrInvalidInput, item.ConnectionID)
		}
		seen[item.ConnectionID] = true
		if item.FolderID != "" && !folders[item.FolderID] {
			return fmt.Errorf("%w: unknown folder %q", plugin.ErrInvalidInput, item.FolderID)
		}
		p := models.ConnectionPlacement{
			UserID: userID, ConnectionID: item.ConnectionID, FolderID: item.FolderID,
			SortOrder: item.SortOrder, UpdatedAt: now,
		}
		if err := placements.Set(ctx, &p); err != nil {
			return err
		}
	}
	return nil
}

// SaveConnectionFolderOrder validates and persists a user's folder ordering.
func SaveConnectionFolderOrder(ctx context.Context, folderStore store.ConnectionFolderStore, userID string, in []ConnectionFolderOrderInput) error {
	existing, err := folderStore.ListByUser(ctx, userID)
	if err != nil {
		return err
	}
	byID := map[string]models.ConnectionFolder{}
	for _, folder := range existing {
		byID[folder.ID] = folder
	}
	parentByID := map[string]string{}
	for _, folder := range existing {
		parentByID[folder.ID] = folder.ParentID
	}
	seen := map[string]bool{}
	now := time.Now()
	for _, item := range in {
		_, ok := byID[item.FolderID]
		if !ok {
			return fmt.Errorf("%w: unknown folder %q", plugin.ErrInvalidInput, item.FolderID)
		}
		if seen[item.FolderID] {
			return fmt.Errorf("%w: duplicate folder %q", plugin.ErrInvalidInput, item.FolderID)
		}
		if item.ParentID == item.FolderID {
			return fmt.Errorf("%w: folder cannot contain itself", plugin.ErrInvalidInput)
		}
		if item.ParentID != "" {
			if _, ok := byID[item.ParentID]; !ok {
				return fmt.Errorf("%w: unknown parent folder %q", plugin.ErrInvalidInput, item.ParentID)
			}
		}
		seen[item.FolderID] = true
		parentByID[item.FolderID] = item.ParentID
	}
	if hasFolderCycle(parentByID) {
		return fmt.Errorf("%w: folder nesting contains a cycle", plugin.ErrInvalidInput)
	}
	for _, item := range in {
		folder := byID[item.FolderID]
		folder.ParentID = item.ParentID
		folder.SortOrder = item.SortOrder
		folder.UpdatedAt = now
		if err := folderStore.Update(ctx, &folder); err != nil {
			return err
		}
	}
	return nil
}

// ReferencesCredential reports whether any connection config uses credentialID.
func (s *ConnectionService) ReferencesCredential(ctx context.Context, credentialID string) (bool, error) {
	conns, err := s.ReferencingCredential(ctx, credentialID)
	return len(conns) > 0, err
}

// ReferencingCredential lists the connections whose config uses credentialID.
func (s *ConnectionService) ReferencingCredential(ctx context.Context, credentialID string) ([]models.Connection, error) {
	conns, err := s.conns.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []models.Connection
	for _, c := range conns {
		if s.usesCredential(c, credentialID) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *ConnectionService) usesCredential(c models.Connection, credentialID string) bool {
	return slices.Contains(s.CredentialRefs(c), credentialID)
}

// CredentialRefs lists the reusable credentials a connection signs in with:
// the ones its visible config references, as the connector resolves them.
func (s *ConnectionService) CredentialRefs(c models.Connection) []string {
	m, ok := s.plugins.Manifest(c.Protocol)
	if !ok {
		if id, _ := c.Config[plugin.CredentialRefField].(string); id != "" {
			return []string{id}
		}
		return nil
	}
	config := m.Config.VisibleValues(
		m.Config.ValuesWithDefaults(c.Config),
		connectionSchemaContext(c.Protocol, c.Transport),
	)
	var ids []string
	for _, key := range credentialRefKeys(m.Config) {
		refs, _ := plugin.CredentialIDs(config[key])
		ids = append(ids, refs...)
	}
	return ids
}

// Detail projects a connection to its non-secret edit view, marking each secret
// field as "set" or "not set" without revealing any value.
func (s *ConnectionService) Detail(ctx context.Context, userID string, conn models.Connection) ConnectionDetail {
	m, _ := s.plugins.Manifest(conn.Protocol)
	state := map[string]string{}
	context := connectionSchemaContext(conn.Protocol, conn.Transport)
	configWithDefaults := m.Config.ValuesWithDefaults(conn.Config)
	for _, key := range m.Config.VisibleSecretKeys(configWithDefaults, context) {
		state[key] = secrets.State(len(conn.Secrets[key]) > 0)
	}
	config := map[string]any{}
	maps.Copy(config, m.Config.VisibleValues(configWithDefaults, context))
	credentialStates := s.credentialRefStates(ctx, userID, m.Config, config)
	recording := conn.Recording
	if recording == nil {
		recording = map[string]string{}
	}
	return ConnectionDetail{
		ID: conn.ID, Name: conn.Name, Protocol: conn.Protocol,
		Transport: conn.Transport, OwnerID: conn.OwnerID,
		Config: config, Secrets: state, Credentials: credentialStates, Recording: recording,
		AIMode: conn.AIMode, AIAllowDestructive: conn.AIAllowDestructive,
		AIAutoApprove: conn.AIAutoApprove, Environment: conn.Environment,
	}
}

func (s *ConnectionService) credentialRefStates(ctx context.Context, userID string, schema plugin.Schema, config map[string]any) map[string]CredentialRefState {
	out := map[string]CredentialRefState{}
	for _, key := range credentialRefKeys(schema) {
		if multipleCredentials(schema, key) {
			out[key] = s.multipleCredentialState(ctx, userID, config, key)
			continue
		}
		id, _ := config[key].(string)
		if strings.TrimSpace(id) == "" {
			out[key] = CredentialRefState{State: "not_set"}
			continue
		}
		cred, ok := s.creds.SummaryIfUsable(ctx, userID, id)
		if !ok {
			delete(config, key)
			out[key] = CredentialRefState{State: "set", Readable: false}
			continue
		}
		out[key] = CredentialRefState{State: "set", Readable: true, Summary: &cred}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// multipleCredentialState lists the credentials of a Multiple field that the
// viewer may read, leaves only their ids in config and counts the rest.
func (s *ConnectionService) multipleCredentialState(ctx context.Context, userID string, config map[string]any, key string) CredentialRefState {
	ids, _ := plugin.CredentialIDs(config[key])
	if len(ids) == 0 {
		delete(config, key)
		return CredentialRefState{State: "not_set"}
	}
	state := CredentialRefState{State: "set", Readable: true}
	readable := []string{}
	for _, id := range ids {
		cred, ok := s.creds.SummaryIfUsable(ctx, userID, id)
		if !ok {
			state.Hidden++
			state.Readable = false
			continue
		}
		readable = append(readable, id)
		state.Summaries = append(state.Summaries, cred)
	}
	config[key] = readable
	return state
}

// resolveRecordingPolicy validates a submitted per-class policy against the
// plugin's declared recording classes. A nil submitted map preserves prior (used
// on update so a projection refresh never silently changes recording). Only
// supported classes are kept, and unsupported classes or policies are rejected.
func resolveRecordingPolicy(m plugin.Manifest, submitted, prior map[string]string) (map[string]string, error) {
	if submitted == nil {
		return prior, nil
	}
	out := map[string]string{}
	for class, pol := range submitted {
		rc := plugin.RecordingClass(class)
		if !m.SupportsRecordingClass(rc) {
			return nil, fmt.Errorf("%w: plugin %q does not support recording class %q", plugin.ErrInvalidInput, m.Name, class)
		}
		if !plugin.ValidRecordingPolicy(plugin.RecordingPolicy(pol)) {
			return nil, fmt.Errorf("%w: invalid recording policy %q", plugin.ErrInvalidInput, pol)
		}
		// Disabled is the default; storing it is redundant noise.
		if plugin.RecordingPolicy(pol) != plugin.PolicyDisabled {
			out[class] = pol
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func resolveFolderColor(color string) (string, error) {
	color = strings.TrimSpace(color)
	if color == "" {
		return defaultFolderColor, nil
	}
	if !folderColors[color] {
		return "", fmt.Errorf("%w: unsupported folder color %q", plugin.ErrInvalidInput, color)
	}
	return color, nil
}

func folderExists(folders []models.ConnectionFolder, id string) bool {
	for _, f := range folders {
		if f.ID == id {
			return true
		}
	}
	return false
}

func hasFolderCycle(parentByID map[string]string) bool {
	visiting := map[string]bool{}
	visited := map[string]bool{}
	var visit func(string) bool
	visit = func(id string) bool {
		if id == "" || visited[id] {
			return false
		}
		if visiting[id] {
			return true
		}
		visiting[id] = true
		if visit(parentByID[id]) {
			return true
		}
		visiting[id] = false
		visited[id] = true
		return false
	}
	for id := range parentByID {
		if visit(id) {
			return true
		}
	}
	return false
}

func nextFolderOrder(folders []models.ConnectionFolder, parentID string) int {
	maxOrder := -1
	for _, f := range folders {
		if f.ParentID != parentID {
			continue
		}
		if f.SortOrder > maxOrder {
			maxOrder = f.SortOrder
		}
	}
	return maxOrder + 1
}

// checkCredentialRefs ensures every referenced credential is usable by ownerID
// and matches the field's selector constraints.
func (s *ConnectionService) checkCredentialRefs(ctx context.Context, ownerID, protocol string, schema plugin.Schema, values map[string]any) error {
	for _, group := range schema.Groups {
		for _, field := range group.Fields {
			if field.Type != plugin.FieldCredentialRef {
				continue
			}
			ids := fieldCredentialIDs(field, values[field.Key])
			if len(ids) == 0 {
				continue
			}
			kinds := credentialSelectorKinds(field.Credential)
			if field.Credential != nil && len(field.Credential.Protocols) > 0 && !slices.Contains(field.Credential.Protocols, protocol) {
				return fmt.Errorf("%w: credential field %q is not valid for protocol %q", plugin.ErrInvalidInput, field.Key, protocol)
			}
			for _, id := range ids {
				if err := s.creds.EnsureUsableFor(ctx, ownerID, id, kinds, protocol); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *ConnectionService) checkCredentialRefsForUpdate(ctx context.Context, actorID string, existing models.Connection, schema plugin.Schema, values map[string]any, preserve []string) error {
	preserved := stringSet(preserve)
	for _, group := range schema.Groups {
		for _, field := range group.Fields {
			if field.Type != plugin.FieldCredentialRef {
				continue
			}
			ids := fieldCredentialIDs(field, values[field.Key])
			if len(ids) == 0 {
				continue
			}
			kinds := credentialSelectorKinds(field.Credential)
			if field.Credential != nil && len(field.Credential.Protocols) > 0 && !slices.Contains(field.Credential.Protocols, existing.Protocol) {
				return fmt.Errorf("%w: credential field %q is not valid for protocol %q", plugin.ErrInvalidInput, field.Key, existing.Protocol)
			}
			kept, _ := plugin.CredentialIDs(existing.Config[field.Key])
			for _, id := range ids {
				userID := actorID
				if preserved[field.Key] && slices.Contains(kept, id) {
					userID = existing.OwnerID
				}
				if err := s.creds.EnsureUsableFor(ctx, userID, id, kinds, existing.Protocol); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *ConnectionService) mergePreservedCredentialRefs(ctx context.Context, actorID string, existing models.Connection, schema plugin.Schema, in ConnectionInput) (map[string]any, error) {
	out := map[string]any{}
	maps.Copy(out, in.Config)
	preserved := stringSet(in.PreserveCredentials)
	if len(preserved) == 0 {
		return out, nil
	}
	credentialFields := map[string]bool{}
	for _, key := range credentialRefKeys(schema) {
		credentialFields[key] = true
	}
	for key := range preserved {
		if !credentialFields[key] {
			return nil, fmt.Errorf("%w: cannot preserve unknown credential field %q", plugin.ErrInvalidInput, key)
		}
		if multipleCredentials(schema, key) {
			ids, err := s.withHiddenCredentials(ctx, actorID, key, existing.Config[key], out[key])
			if err != nil {
				return nil, err
			}
			out[key] = ids
			continue
		}
		if id, _ := existing.Config[key].(string); strings.TrimSpace(id) != "" {
			out[key] = id
		}
	}
	return out, nil
}

// withHiddenCredentials adds to the submitted ids of a Multiple field the
// stored ones the actor may not see, which the edit form could not resubmit.
func (s *ConnectionService) withHiddenCredentials(ctx context.Context, actorID, key string, stored, submitted any) ([]string, error) {
	ids, ok := plugin.CredentialIDs(submitted)
	if !ok {
		return nil, fmt.Errorf("%w: %s must be a list of credential ids", plugin.ErrInvalidInput, key)
	}
	kept, _ := plugin.CredentialIDs(stored)
	for _, id := range kept {
		if _, visible := s.creds.SummaryIfUsable(ctx, actorID, id); !visible && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func stringSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out[value] = true
		}
	}
	return out
}

func credentialRefKeys(schema plugin.Schema) []string {
	var keys []string
	for _, group := range schema.Groups {
		for _, field := range group.Fields {
			if field.Type == plugin.FieldCredentialRef {
				keys = append(keys, field.Key)
			}
		}
	}
	return keys
}

func multipleCredentials(schema plugin.Schema, key string) bool {
	field, ok := schema.Field(key)
	return ok && field.Credential != nil && field.Credential.Multiple
}

// fieldCredentialIDs reads the credential ids a credential_ref field holds.
func fieldCredentialIDs(field plugin.Field, value any) []string {
	if field.Credential != nil && field.Credential.Multiple {
		ids, _ := plugin.CredentialIDs(value)
		return ids
	}
	if id, _ := value.(string); strings.TrimSpace(id) != "" {
		return []string{id}
	}
	return nil
}

func credentialSelectorKinds(selector *plugin.CredentialSelector) []string {
	if selector == nil || selector.Kind == "" {
		return nil
	}
	return []string{string(selector.Kind)}
}

// resolveTransport defaults to the plugin's first declared transport and rejects
// unsupported transports.
func resolveTransport(m plugin.Manifest, requested string) (string, error) {
	if requested == "" {
		if len(m.SupportedTransports) == 0 {
			return "", fmt.Errorf("%w: protocol %q has no supported transports", plugin.ErrInvalidInput, m.Name)
		}
		return string(m.SupportedTransports[0]), nil
	}
	t := plugin.Transport(requested)
	if !m.SupportsTransport(t) {
		return "", fmt.Errorf("%w: transport %q is not supported by %q", plugin.ErrInvalidInput, requested, m.Name)
	}
	return requested, nil
}

func connectionSchemaContext(protocol, transport string) map[string]any {
	if transport == "" {
		transport = string(plugin.TransportDirect)
	}
	return map[string]any{
		plugin.SchemaContextProtocol:  protocol,
		plugin.SchemaContextTransport: transport,
	}
}

// secretKeys returns the keys of all Secret==true fields in a schema.
func secretKeys(schema plugin.Schema) []string {
	var keys []string
	for _, group := range schema.Groups {
		for _, field := range group.Fields {
			if field.Secret {
				keys = append(keys, field.Key)
			}
		}
	}
	return keys
}

// splitSecrets separates a submitted value map into the non-secret config to
// store as plaintext and the non-blank secret values to encrypt.
func splitSecrets(schema plugin.Schema, in map[string]any) (config map[string]any, plain map[string]string) {
	secret := map[string]bool{}
	known := map[string]bool{}
	for _, key := range secretKeys(schema) {
		secret[key] = true
	}
	for _, group := range schema.Groups {
		for _, field := range group.Fields {
			known[field.Key] = true
		}
	}
	config = map[string]any{}
	plain = map[string]string{}
	for k, v := range in {
		if !known[k] {
			continue
		}
		if secret[k] {
			if str, ok := v.(string); ok && strings.TrimSpace(str) != "" {
				plain[k] = str
			}
			continue
		}
		config[k] = v
	}
	return config, plain
}

func isBlank(v any) bool {
	if v == nil {
		return true
	}
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) == ""
}

func (s *ConnectionService) checkPluginConfig(ctx context.Context, protocol string, config map[string]any) error {
	plg, ok := s.plugins.Get(protocol)
	if !ok {
		return nil
	}
	checker, ok := plg.(plugin.ConfigChecker)
	if !ok {
		return nil
	}
	fields, err := checker.CheckConfig(ctx, config)
	if err != nil {
		return err
	}
	if len(fields) > 0 {
		return &plugin.ValidationError{Fields: fields}
	}
	return nil
}
