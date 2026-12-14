import type { Icon, Layout, PluginCategoryInfo, Transport } from "./core";
import type { CredentialKindInfo, Schema } from "./schema";
import type { Action, PanelConfigSchema, Stream, Tab } from "./panels";
import type { RecordingCapability } from "./recording";
import type { ResourceType, ScopeFilter, TreeGroup } from "./resources";

export interface AgentProfile {
  modes: string[];
  riskNote?: string;
}

export interface PluginSummary {
  name: string;
  title: string;
  icon: Icon;
  category: PluginCategoryInfo;
  description?: string;
}

export interface PluginProjection {
  apiVersion: number;
  name: string;
  version: string;
  title: string;
  description: string;
  icon: Icon;
  category: PluginCategoryInfo;
  config: Schema;
  capabilities: string[];
  credentialKinds?: CredentialKindInfo[];
  supportedTransports: Transport[];
  agent?: AgentProfile;
  layout: Layout;
  tabs?: Tab[];
  tree?: TreeGroup[];
  defaultNode?: string;
  resources?: ResourceType[];
  actions?: Action[];
  headerActions?: string[];
  scope?: ScopeFilter[];
  streams?: Stream[];
  recording?: RecordingCapability[];
  panelConfigSchemas?: Record<string, PanelConfigSchema>;
  // privilegedRoutes are the write routes a panel save confirms by a typed phrase.
  privilegedRoutes?: string[];
  // criticalRoutes are the write routes the gateway holds for its own typed
  // phrase; a save through one is confirmed in the gateway's dialog.
  criticalRoutes?: string[];
}
