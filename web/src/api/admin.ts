import { api } from "./client";
import { auditQuery } from "./activity";
import type { Role } from "../constants/roles";
import type {
  AdminUser,
  AuditFilters,
  AuditPage,
  MarketList,
  ProtocolAdminList,
  ProtocolAvailability,
  UserConnectionSummary,
  UserSummary,
} from "../types/projection";

export interface UserCreate {
  username: string;
  email: string;
  displayName: string;
  role: Role;
  password: string;
}

export interface UserUpdate {
  email: string;
  displayName: string;
  role: Role;
  disabled: boolean;
}

// adminUsersApi centralizes the admin user-management endpoints so route strings
// live in one place.
export const adminUsersApi = {
  list: () => api.get<AdminUser[]>("/admin/users"),
  get: (id: string) => api.get<AdminUser>(`/admin/users/${id}`),
  create: (body: UserCreate) => api.post<AdminUser>("/admin/users", body),
  update: (id: string, body: UserUpdate) =>
    api.put<AdminUser>(`/admin/users/${id}`, body),
  activate: (id: string) => api.post<AdminUser>(`/admin/users/${id}/activate`),
  deactivate: (id: string) =>
    api.post<AdminUser>(`/admin/users/${id}/deactivate`),
  resetTwoFactor: (id: string) =>
    api.post<AdminUser>(`/admin/users/${id}/reset-2fa`),
  unlockLogin: (id: string) =>
    api.post<AdminUser>(`/admin/users/${id}/unlock-login`),
  connections: (id: string) =>
    api.get<UserConnectionSummary[]>(`/admin/users/${id}/connections`),
  audit: (id: string, limit: number, offset: number, filters?: AuditFilters) =>
    api.get<AuditPage>(
      `/admin/users/${id}/audit?${auditQuery(limit, offset, filters)}`,
    ),
  // Directory lookup for the share picker (admin-only enumeration).
  search: (query: string) => {
    const sp = new URLSearchParams();
    if (query.trim()) sp.set("query", query.trim());
    const qs = sp.toString();
    return api.get<UserSummary[]>(`/admin/users/search${qs ? `?${qs}` : ""}`);
  },
};

export const adminSettingsApi = {
  emailStatus: () => api.get<{ enabled: boolean }>("/admin/email"),
};

// adminProtocolsApi manages per-protocol availability (built-in and external).
export const adminProtocolsApi = {
  list: () => api.get<ProtocolAdminList>("/admin/protocols"),
  setAvailability: (name: string, availability: ProtocolAvailability) =>
    api.put<void>(`/admin/protocols/${name}`, { availability }),
};

// adminMarketApi browses the plugin registry and installs/updates plugins.
export const adminMarketApi = {
  list: () => api.get<MarketList>("/admin/market"),
  install: (name: string, version?: string) =>
    api.post<{ name: string; version: string; updated: boolean }>(
      `/admin/market/${name}/install`,
      version ? { version } : {},
    ),
  uninstall: (name: string) =>
    api.del<{ name: string; uninstalled: boolean }>(`/admin/market/${name}`),
};
