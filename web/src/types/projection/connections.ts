import type { Icon, Transport } from "./core";
import type { CredentialKind } from "./schema";

export const GrantAccess = {
  View: "view",
  Manage: "manage",
  Privileged: "privileged",
} as const;
export type GrantAccess = (typeof GrantAccess)[keyof typeof GrantAccess];

export const ConnectionAccess = {
  Owner: "owner",
  Admin: "admin",
  View: GrantAccess.View,
  Manage: GrantAccess.Manage,
  Privileged: GrantAccess.Privileged,
} as const;
export type ConnectionAccess =
  (typeof ConnectionAccess)[keyof typeof ConnectionAccess];

export const ConnectionStatus = {
  Offline: "offline",
} as const;
export type ConnectionStatus =
  (typeof ConnectionStatus)[keyof typeof ConnectionStatus];

export interface ConnectionSummary {
  id: string;
  name: string;
  protocol: string;
  icon?: Icon;
  transport: Transport;
  config?: Record<string, unknown>;
  online?: boolean;
  status?: ConnectionStatus;
  canManage?: boolean;
  // canAdminSettings: an administrator may change this connection's
  // admin-only settings without owning it.
  canAdminSettings?: boolean;
  canShare?: boolean;
  access?: ConnectionAccess;
  owned?: boolean;
  ownerName?: string;
  sharedWithMe?: boolean;
  sharedByMe?: boolean;
  recording?: Record<string, string>;
  aiMode?: string;
  aiAllowDestructive?: boolean;
  aiAutoApprove?: boolean;
  folderId?: string;
  sortOrder?: number;
  environment?: ConnectionEnvironment;
  favorite?: boolean;
  /** Outcome of the user's last session, kept by the server across reloads. */
  health?: "ok" | "error";
  healthCause?: string;
  healthAt?: string;
}

export const ConnectionEnvironment = {
  None: "",
  Dev: "dev",
  Test: "test",
  Staging: "staging",
  Prod: "prod",
} as const;
export type ConnectionEnvironment =
  (typeof ConnectionEnvironment)[keyof typeof ConnectionEnvironment];

export const FolderColor = {
  Slate: "slate",
  Blue: "blue",
  Teal: "teal",
  Emerald: "emerald",
  Amber: "amber",
  Rose: "rose",
  Violet: "violet",
  Cyan: "cyan",
} as const;
export type FolderColor = (typeof FolderColor)[keyof typeof FolderColor];

export interface ConnectionFolder {
  id: string;
  parentId?: string;
  name: string;
  color: FolderColor;
  sortOrder: number;
}

export interface ShareGrant {
  id: string;
  subjectId: string;
  username?: string;
  displayName?: string;
  access: GrantAccess;
}

export interface CredentialSummary {
  id: string;
  name: string;
  kind: CredentialKind;
  ownerId?: string;
  ownerName?: string;
  values?: Record<string, string>;
  protocols?: string[];
  updatedAt?: string;
}

export interface ConnectionDetail {
  id: string;
  name: string;
  protocol: string;
  transport: Transport;
  ownerId: string;
  config: Record<string, unknown>;
  secrets: Record<string, string>;
  credentials?: Record<string, CredentialRefState>;
  recording?: Record<string, string>;
  aiMode?: string;
  aiAllowDestructive?: boolean;
  aiAutoApprove?: boolean;
  environment?: ConnectionEnvironment;
  version?: number;
  adminSettingsOnly?: boolean;
  // adminSettingsCleared names the admin-only settings a save cleared
  // because the connection now reaches a different target.
  adminSettingsCleared?: string[];
}

export interface CredentialRefState {
  state: CredentialRefStateKind;
  readable: boolean;
  summary?: CredentialSummary;
}

export const CredentialRefStateKind = {
  Set: "set",
  NotSet: "not_set",
} as const;
export type CredentialRefStateKind =
  (typeof CredentialRefStateKind)[keyof typeof CredentialRefStateKind];

export interface UserConnectionSummary {
  id: string;
  name: string;
  protocol: string;
  icon?: Icon;
  createdAt: string;
}
