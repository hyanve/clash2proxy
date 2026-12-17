export interface RegionStat {
  region: string;
  total_nodes: number;
  healthy_nodes: number;
  unique_exit_ips: number;
}

export interface HourlyTrafficPoint {
  hour: string;
  tx_bytes: number;
  rx_bytes: number;
  total_bytes: number;
  requests: number;
}

export interface DashboardData {
  total_nodes: number;
  enabled_nodes: number;
  healthy_nodes: number;
  unique_exit_ips: number;
  active_connections: number;
  active_sticky_sessions: number;
  total_subscriptions: number;
  total_accounts: number;
  total_traffic_bytes: number;
  region_stats: RegionStat[];
  hourly_stats: HourlyTrafficPoint[];
}

export interface URLTestResult {
  node_id: number;
  node_name?: string;
  node_region?: string;
  exit_ip?: string;
  url: string;
  reachable: boolean;
  status_code: number;
  latency_ms: number;
  cf_blocked: boolean;
  cf_reason?: string;
  server_header?: string;
  title?: string;
  error?: string;
}

export interface BatchURLTestResponse {
  url: string;
  total: number;
  passed: number;
  cf_blocked: number;
  failed: number;
  results: URLTestResult[];
}

export interface Subscription {
  id: number;
  name: string;
  source_type: 'url' | 'file' | 'manual';
  url: string;
  proxy_mode: 'direct' | 'pool' | 'custom';
  proxy_url?: string;
  auto_update_minutes: number;
  include_regex: string;
  exclude_regex: string;
  enabled: boolean;
  upload_bytes: number;
  download_bytes: number;
  total_bytes: number;
  expire_at?: string;
  node_count: number;
  last_error: string;
  last_sync_at?: string;
  created_at: string;
}

export interface ProxyNode {
  id: number;
  subscription_id: number;
  fingerprint: string;
  name: string;
  protocol: string;
  enabled: boolean;
  parsed_region: string;
  probed_region: string;
  manual_region: string;
  effective_region: string;
  exit_ip: string;
  latency_ms: number;
  alive: boolean;
  in_cooldown: boolean;
  fail_count: number;
  last_probe_at?: string;
  total_tx_bytes: number;
  total_rx_bytes: number;
}

export interface NodePool {
  id: number;
  name: string;
  description: string;
  subscription_ids: number[];
  regions: string[];
  node_ids: number[];
  target_probe_url?: string;
  target_probe_ua?: string;
  exclude_cf_blocked?: boolean;
  blocked_node_count?: number;
}

export interface ProxyAccount {
  id: number;
  username: string;
  password: string;
  enabled: boolean;
  expire_at?: string;
  traffic_limit_bytes: number;
  traffic_used_bytes: number;
  max_concurrency: number;
  default_pool_id: number;
  ip_whitelist: string[];
  remark: string;
  active_connections?: number;
}

export interface ProxyListener {
  id: number;
  name: string;
  listen_addr: string;
  tls_enabled: boolean;
  tls_cert_pem?: string;
  tls_key_pem?: string;
  default_pool_id: number;
  default_region: string;
  enabled: boolean;
  is_primary: boolean;
}

export interface BlacklistRule {
  id: number;
  rule_type: 'domain_suffix' | 'domain_wildcard' | 'ip_cidr';
  pattern: string;
  remark: string;
  enabled: boolean;
  built_in: boolean;
  created_at: string;
}

export interface AccessLog {
  id: number;
  timestamp: string;
  client_ip: string;
  account_name: string;
  protocol: string;
  target: string;
  req_region: string;
  session_id: string;
  node_id: number;
  node_name: string;
  node_region: string;
  exit_ip: string;
  retries: number;
  duration_ms: number;
  tx_bytes: number;
  rx_bytes: number;
  status: string;
  error?: string;
}

export interface SystemSettings {
  probe_url: string;
  probe_fallback_url: string;
  probe_interval_sec: number;
  probe_timeout_sec: number;
  probe_concurrency: number;
  dial_timeout_sec: number;
  max_retry_count: number;
  circuit_break_threshold: number;
  circuit_break_cooldown_sec: number;
  default_sticky_ttl_min: number;
  block_private_ips: boolean;
  default_exclude_regex: string;
  proxy_host?: string;
  proxy_port?: string;
}
