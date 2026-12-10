export interface Project {
  id: string;
  name: string;
  description: string;
  created_at: string;
}

export interface BotRecord {
  id: number;
  project_id: string;
  token: string;
  username: string;
  first_name: string;
  description: string;
  short_description: string;
  commands_json: string;
  privacy_mode: boolean;
  can_join_groups: boolean;
  webhook_url: string;
  webhook_last_error_message: string;
  star_balance: number;
}

export interface UserRecord {
  id: number;
  project_id: string;
  username: string;
  first_name: string;
  last_name: string;
  language_code: string;
  is_premium: boolean;
  is_banned: boolean;
  is_deactivated?: boolean;
  star_balance: number;
  tags: string;
}

export interface ChatRecord {
  id: number;
  project_id: string;
  type: 'private' | 'group' | 'supergroup' | 'channel';
  title: string;
  username: string;
  description: string;
  pinned_message_id: number;
  is_forum?: boolean;
  migrated_to_chat_id?: number;
}

export interface FidelityConfig {
  parse_mode_strict: boolean;
  enforce_limits: boolean;
  enforce_initiate_rule: boolean;
  enforce_48h_delete_window: boolean;
  enforce_allowed_updates_defaults: boolean;
  enforce_concurrent_poller_lock: boolean;
  enforce_callback_ttl: boolean;
  enforce_reply_target_exists: boolean;
  enforce_edit_ownership_and_type: boolean;
  enforce_per_bot_file_id: boolean;
  enforce_rate_limits: boolean;
  realistic_64bit_ids: boolean;
  local_bot_api_server_mode: boolean;
}

export interface ChatMemberRecord {
  chat_id: number;
  user_id: number;
  status: string;
  can_send_messages: boolean;
  can_delete_messages: boolean;
  can_pin_messages: boolean;
  can_restrict_members: boolean;
  can_promote_members: boolean;
  can_post_messages: boolean;
}

export interface InlineButton {
  text: string;
  url?: string;
  callback_data?: string;
  pay?: boolean;
}

export interface PollOption {
  text: string;
  voter_count: number;
}

export interface PollData {
  id: string;
  question: string;
  options: PollOption[];
  total_voter_count: number;
  is_closed: boolean;
  type: string;
}

export interface RichMessageBlock {
  '@type'?: string;
  type?: string;
  level?: number;
  text?: string;
  language?: string;
  rows?: string[][];
  items?: Array<string | { text: string; done?: boolean }>;
}

export interface RichMessageData {
  format: string;
  raw_text?: string;
  blocks: RichMessageBlock[];
}

export interface WidgetData {
  id: string;
  title?: string;
  html: string;
  width?: number;
  height?: number;
}

export interface ChecklistTaskData {
  id: number;
  text: string;
  completion_date?: number;
}

export interface ChecklistData {
  title: string;
  tasks: ChecklistTaskData[];
  others_can_mark_tasks_as_done?: boolean;
}

export interface PaidMediaInfoData {
  star_count: number;
  paid_media: Array<{ type: string; width?: number; height?: number }>;
}

export interface DiceData {
  emoji: string;
  value: number;
}

export interface VenueData {
  title: string;
  address: string;
}

export interface MessageRecord {
  id: number;
  project_id: string;
  bot_id: number;
  chat_id: number;
  message_id: number;
  from_user_id: number;
  is_from_bot: boolean;
  is_ephemeral?: boolean;
  receiver_user_id?: number;
  ephemeral_message_id?: number;
  text: string;
  caption: string;
  media_type: string;
  file_id: string;
  reply_to_message_id: number;
  reply_markup_json: string;
  payload_json: string;
  edited: boolean;
  deleted: boolean;
  created_at: string;
}

export interface APIRequestLog {
  id: number;
  project_id: string;
  bot_id: number;
  chat_id: number;
  http_method: string;
  api_method: string;
  path: string;
  request_headers: string;
  request_body: string;
  response_body: string;
  status_code: number;
  ok: boolean;
  error_code: number;
  error_message: string;
  duration_ms: number;
  fault_injected: string;
  created_at: string;
}

export interface UpdateRecord {
  update_id: number;
  bot_id: number;
  update_type: string;
  payload_json: string;
  acknowledged: boolean;
  created_at: string;
}

export interface CallbackQueryRecord {
  id: string;
  bot_id: number;
  chat_id: number;
  message_id: number;
  from_user_id: number;
  data: string;
  answered: boolean;
  answer_text: string;
  show_alert: boolean;
  created_at: string;
}

export interface InvoiceRecord {
  id: string;
  bot_id: number;
  chat_id: number;
  message_id: number;
  user_id: number;
  title: string;
  description: string;
  payload: string;
  currency: string;
  total_amount: number;
  invoice_link: string;
  status: string;
  telegram_payment_charge_id: string;
  pre_checkout_error: string;
  created_at: string;
}

export interface FaultRule {
  id: string;
  name: string;
  type: string;
  enabled: boolean;
  bot_id?: number;
  method?: string;
  probability: number;
  delay_ms?: number;
  retry_after?: number;
  max_count?: number;
  hit_count: number;
}

export interface WebhookDeliveryRecord {
  id: number;
  bot_id: number;
  update_id: number;
  url: string;
  status_code: number;
  attempt: number;
  success: boolean;
  duration_ms: number;
  error_message: string;
  created_at: string;
}

export interface ScenarioRecord {
  id: string;
  project_id: string;
  name: string;
  format: string;
  content: string;
}

export interface TestRunRecord {
  id: string;
  scenario_name: string;
  status: string;
  duration_ms: number;
  report_json: string;
  created_at: string;
}

export interface SnapshotRecord {
  id: string;
  name: string;
  size_bytes: number;
  created_at: string;
}

export interface LiveEvent {
  type: string;
  project_id: string;
  bot_id?: number;
  chat_id?: number;
  data?: unknown;
  timestamp: string;
}
