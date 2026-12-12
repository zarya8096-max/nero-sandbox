import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api } from './api';
import type {
  APIRequestLog,
  BotRecord,
  CallbackQueryRecord,
  ChatMemberRecord,
  ChatRecord,
  ChecklistData,
  DiceData,
  FaultRule,
  FidelityConfig,
  InlineButton,
  InvoiceRecord,
  LiveEvent,
  MessageRecord,
  PaidMediaInfoData,
  PollData,
  Project,
  RichMessageBlock,
  RichMessageData,
  ScenarioRecord,
  SnapshotRecord,
  TestRunRecord,
  UpdateRecord,
  UserRecord,
  VenueData,
  WebhookDeliveryRecord,
  WidgetData
} from './types';

type LeftTab = 'bots' | 'users' | 'chats' | 'scenarios' | 'faults' | 'payments' | 'settings';
type RightTab = 'inspector' | 'updates' | 'status' | 'callbacks';
type BottomTab = 'timeline' | 'logs' | 'tests' | 'network';

function prettyJSON(raw: string | unknown): string {
  if (typeof raw === 'string') {
    try {
      return JSON.stringify(JSON.parse(raw), null, 2);
    } catch {
      return raw;
    }
  }
  return JSON.stringify(raw, null, 2);
}

function renderRichBlock(block: RichMessageBlock, idx: number): React.ReactNode {
  const bType = block['@type'] || block.type || 'RichBlockParagraph';
  if (bType === 'RichBlockSectionHeading') {
    const size = block.level === 1 ? 16 : block.level === 2 ? 14 : 13;
    return <div key={idx} className="rich-heading" style={{ fontSize: size }}>{block.text}</div>;
  }
  if (bType === 'RichBlockTable' && Array.isArray(block.rows) && block.rows.length > 0) {
    const [head, ...body] = block.rows;
    return (
      <table key={idx} className="rich-table">
        <thead>
          <tr>{head.map((c, cIdx) => <th key={cIdx}>{c}</th>)}</tr>
        </thead>
        {body.length > 0 && (
          <tbody>
            {body.map((row, rIdx) => (
              <tr key={rIdx}>{row.map((c, cIdx) => <td key={cIdx}>{c}</td>)}</tr>
            ))}
          </tbody>
        )}
      </table>
    );
  }
  if (bType === 'RichBlockPreformatted') {
    return (
      <pre key={idx} className="rich-code">
        {block.language ? <div style={{ color: 'var(--text-muted)', fontSize: 10, marginBottom: 3 }}>{block.language}</div> : null}
        <code>{block.text}</code>
      </pre>
    );
  }
  if (bType === 'RichBlockList' && Array.isArray(block.items)) {
    return (
      <ul key={idx} className="rich-list">
        {block.items.map((it, iIdx) => (
          <li key={iIdx}>{typeof it === 'string' ? it : it.text}</li>
        ))}
      </ul>
    );
  }
  if (bType === 'RichBlockChecklist' && Array.isArray(block.items)) {
    return (
      <div key={idx}>
        {block.items.map((it, iIdx) => {
          const item = typeof it === 'string' ? { text: it, done: false } : it;
          return (
            <div key={iIdx} className={`checklist-task ${item.done ? 'done' : ''}`}>
              <span>{item.done ? '☑' : '☐'}</span>
              <span>{item.text}</span>
            </div>
          );
        })}
      </div>
    );
  }
  if (bType === 'RichBlockMath') {
    return <div key={idx} className="rich-math">{block.text}</div>;
  }
  if (bType === 'RichBlockBlockQuotation') {
    return <blockquote key={idx} className="rich-quote">{block.text}</blockquote>;
  }
  return <div key={idx}>{block.text || ''}</div>;
}

const DEFAULT_SCENARIO_YAML = `name: Onboarding smoke test
steps:
  - action: send_message
    text: /start
  - assert:
      type: message_exists
      timeout_ms: 3000
`;

export const App: React.FC = () => {
  const [theme, setTheme] = useState<'dark' | 'light'>(() =>
    (typeof localStorage !== 'undefined' && (localStorage.getItem('nero_theme') as 'dark' | 'light')) || 'dark'
  );
  const [wsConnected, setWsConnected] = useState(false);
  const [loading, setLoading] = useState(true);
  const [errorBanner, setErrorBanner] = useState<string | null>(null);
  const [toast, setToast] = useState<string | null>(null);

  // Core workspace state
  const [projects, setProjects] = useState<Project[]>([]);
  const [projectId, setProjectId] = useState('default');
  const [baseUrl, setBaseUrl] = useState('http://127.0.0.1:8787');
  const [bots, setBots] = useState<BotRecord[]>([]);
  const [activeBotId, setActiveBotId] = useState<number>(0);
  const [users, setUsers] = useState<UserRecord[]>([]);
  const [activeUserId, setActiveUserId] = useState<number>(0);
  const [chats, setChats] = useState<ChatRecord[]>([]);
  const [activeChatId, setActiveChatId] = useState<number>(0);
  const [chatMembers, setChatMembers] = useState<ChatMemberRecord[]>([]);
  const [messages, setMessages] = useState<MessageRecord[]>([]);
  const [msgSearch, setMsgSearch] = useState('');
  const [replyToId, setReplyToId] = useState<number>(0);
  const [composerText, setComposerText] = useState('');
  const [chatAction, setChatAction] = useState<string>('');

  // Inspector / Debug state
  const [requests, setRequests] = useState<APIRequestLog[]>([]);
  const [selectedReq, setSelectedReq] = useState<APIRequestLog | null>(null);
  const [reqMethodFilter, setReqMethodFilter] = useState('');
  const [reqOnlyErrors, setReqOnlyErrors] = useState(false);
  const [updates, setUpdates] = useState<UpdateRecord[]>([]);
  const [callbacks, setCallbacks] = useState<CallbackQueryRecord[]>([]);
  const [invoices, setInvoices] = useState<InvoiceRecord[]>([]);
  const [faults, setFaults] = useState<FaultRule[]>([]);
  const [faultSeed, setFaultSeed] = useState<string>('42');
  const [webhooks, setWebhooks] = useState<WebhookDeliveryRecord[]>([]);
  const [scenarios, setScenarios] = useState<ScenarioRecord[]>([]);
  const [testRuns, setTestRuns] = useState<TestRunRecord[]>([]);
  const [snapshots, setSnapshots] = useState<SnapshotRecord[]>([]);
  const [fidelity, setFidelity] = useState<FidelityConfig | null>(null);
  const [timeline, setTimeline] = useState<LiveEvent[]>([]);
  const [timelineFilter, setTimelineFilter] = useState('');

  // Panel tabs & sizing
  const [leftTab, setLeftTab] = useState<LeftTab>('chats');
  const [rightTab, setRightTab] = useState<RightTab>('inspector');
  const [bottomTab, setBottomTab] = useState<BottomTab>('timeline');
  const [showBottom, setShowBottom] = useState(true);
  const [leftWidth, setLeftWidth] = useState(290);
  const [rightWidth, setRightWidth] = useState(360);
  const [bottomHeight, setBottomHeight] = useState(190);
  const [mobilePane, setMobilePane] = useState<'left' | 'center' | 'right'>('center');

  // Form states
  const [newProjectName, setNewProjectName] = useState('');
  const [newBotUser, setNewBotUser] = useState('');
  const [newBotName, setNewBotName] = useState('');
  const [newUserName, setNewUserName] = useState('');
  const [newUserFirst, setNewUserFirst] = useState('');
  const [newUserPremium, setNewUserPremium] = useState(false);
  const [newChatType, setNewChatType] = useState<'group' | 'supergroup' | 'channel'>('supergroup');
  const [newChatTitle, setNewChatTitle] = useState('');
  const [newFaultType, setNewFaultType] = useState('http_429');
  const [newFaultMethod, setNewFaultMethod] = useState('');
  const [newFaultCount, setNewFaultCount] = useState('1');
  const [scenarioName, setScenarioName] = useState('Smoke Scenario');
  const [scenarioDraft, setScenarioDraft] = useState(DEFAULT_SCENARIO_YAML);
  const [injectUpdateDraft, setInjectUpdateDraft] = useState('{"message":{"message_id":999,"date":1700000000,"chat":{"id":100001,"type":"private"},"text":"/ping"}}');

  const searchInputRef = useRef<HTMLInputElement>(null);
  const chatEndRef = useRef<HTMLDivElement>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const activeChatIdRef = useRef<number>(0);
  const msgSearchRef = useRef<string>('');
  const wsRefreshTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const showToast = useCallback((msg: string) => {
    setToast(msg);
    setTimeout(() => setToast((cur) => (cur === msg ? null : cur)), 3200);
  }, []);

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme);
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem('nero_theme', theme);
    }
  }, [theme]);

  const loadWorkspace = useCallback(async (pid: string) => {
    try {
      setErrorBanner(null);
      const [projRes, botRes, userRes, chatRes, reqRes, updRes, cbRes, invRes, fltRes, whRes, scRes, trRes, snRes, fidRes] =
        await Promise.all([
          api.get<{ projects: Project[] }>('/api/v1/projects'),
          api.get<{ bots: BotRecord[]; base_url: string }>(`/api/v1/bots?project_id=${encodeURIComponent(pid)}`),
          api.get<{ users: UserRecord[] }>(`/api/v1/users?project_id=${encodeURIComponent(pid)}`),
          api.get<{ chats: ChatRecord[] }>(`/api/v1/chats?project_id=${encodeURIComponent(pid)}`),
          api.get<{ requests: APIRequestLog[] }>(`/api/v1/inspector/requests?project_id=${encodeURIComponent(pid)}&limit=100`),
          api.get<{ updates: UpdateRecord[] }>(`/api/v1/updates?project_id=${encodeURIComponent(pid)}&limit=50`),
          api.get<{ callbacks: CallbackQueryRecord[] }>(`/api/v1/callbacks?project_id=${encodeURIComponent(pid)}&limit=50`),
          api.get<{ invoices: InvoiceRecord[] }>(`/api/v1/invoices?project_id=${encodeURIComponent(pid)}`),
          api.get<{ rules: FaultRule[]; seed: number }>('/api/v1/faults'),
          api.get<{ deliveries: WebhookDeliveryRecord[] }>(`/api/v1/webhooks/deliveries?project_id=${encodeURIComponent(pid)}&limit=50`),
          api.get<{ scenarios: ScenarioRecord[] }>(`/api/v1/scenarios?project_id=${encodeURIComponent(pid)}`),
          api.get<{ runs: TestRunRecord[] }>(`/api/v1/test-runs?project_id=${encodeURIComponent(pid)}&limit=30`),
          api.get<{ snapshots: SnapshotRecord[] }>(`/api/v1/snapshots?project_id=${encodeURIComponent(pid)}`),
          api.get<{ fidelity: FidelityConfig }>('/api/v1/fidelity')
        ]);

      setProjects(projRes.projects || []);
      setBots(botRes.bots || []);
      if (botRes.base_url) setBaseUrl(botRes.base_url);
      setUsers(userRes.users || []);
      setChats(chatRes.chats || []);
      setRequests(reqRes.requests || []);
      setUpdates(updRes.updates || []);
      setCallbacks(cbRes.callbacks || []);
      setInvoices(invRes.invoices || []);
      setFaults(fltRes.rules || []);
      if (fltRes.seed) setFaultSeed(String(fltRes.seed));
      setWebhooks(whRes.deliveries || []);
      setScenarios(scRes.scenarios || []);
      setTestRuns(trRes.runs || []);
      setSnapshots(snRes.snapshots || []);
      if (fidRes.fidelity) setFidelity(fidRes.fidelity);

      setActiveBotId((cur) => (cur && botRes.bots.some((b) => b.id === cur) ? cur : botRes.bots[0]?.id || 0));
      setActiveUserId((cur) => (cur && userRes.users.some((u) => u.id === cur) ? cur : userRes.users[0]?.id || 0));
      setActiveChatId((cur) => (cur && chatRes.chats.some((c) => c.id === cur) ? cur : chatRes.chats[0]?.id || 0));
    } catch (err) {
      setErrorBanner(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  const loadMessages = useCallback(async (pid: string, cid: number, search: string) => {
    if (!cid) {
      setMessages([]);
      return;
    }
    try {
      const q = new URLSearchParams({ project_id: pid, chat_id: String(cid), limit: '250' });
      if (search.trim()) q.set('search', search.trim());
      const res = await api.get<{ messages: MessageRecord[] }>(`/api/v1/messages?${q.toString()}`);
      setMessages(res.messages || []);
      const chatInfo = await api.get<{ members: ChatMemberRecord[] }>(`/api/v1/chats/${cid}`);
      setChatMembers(chatInfo.members || []);
    } catch {
      // keep previous messages on transient error
    }
  }, []);

  useEffect(() => {
    activeChatIdRef.current = activeChatId;
  }, [activeChatId]);

  useEffect(() => {
    msgSearchRef.current = msgSearch;
  }, [msgSearch]);

  useEffect(() => {
    void loadWorkspace(projectId);
  }, [projectId, loadWorkspace]);

  useEffect(() => {
    void loadMessages(projectId, activeChatId, msgSearch);
  }, [projectId, activeChatId, msgSearch, loadMessages]);

  const scheduleWorkspaceRefresh = useCallback(() => {
    if (wsRefreshTimerRef.current) {
      clearTimeout(wsRefreshTimerRef.current);
    }
    wsRefreshTimerRef.current = setTimeout(() => {
      wsRefreshTimerRef.current = null;
      void loadWorkspace(projectId);
    }, 150);
  }, [projectId, loadWorkspace]);

  // Live WebSocket stream (stays open across chat switches & search typing; patches state directly)
  useEffect(() => {
    if (typeof WebSocket === 'undefined') return;
    let cancelled = false;
    let ws: WebSocket | null = null;
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;

    const connect = () => {
      if (cancelled) return;
      const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      ws = new WebSocket(`${proto}//${window.location.host}/ws?project_id=${encodeURIComponent(projectId)}`);
      ws.onopen = () => setWsConnected(true);
      ws.onclose = () => {
        setWsConnected(false);
        if (!cancelled) {
          reconnectTimer = setTimeout(connect, 1500);
        }
      };
      ws.onmessage = (ev) => {
        try {
          const parsed = JSON.parse(ev.data) as LiveEvent;
          setTimeline((prev) => [parsed, ...prev].slice(0, 200));

          const curChat = activeChatIdRef.current;
          const curSearch = msgSearchRef.current;

          if (parsed.type === 'message_created') {
            const msg = parsed.data as MessageRecord | undefined;
            if (msg && msg.chat_id === curChat && !curSearch) {
              setMessages((prev) => (prev.some((m) => m.message_id === msg.message_id && m.chat_id === msg.chat_id) ? prev : [...prev, msg]));
            } else if (curSearch && parsed.chat_id === curChat) {
              void loadMessages(projectId, curChat, curSearch);
            }
          } else if (parsed.type === 'message_edited') {
            const msg = parsed.data as MessageRecord | undefined;
            if (msg && msg.chat_id === curChat && !curSearch) {
              setMessages((prev) => {
                const idx = prev.findIndex((m) => m.chat_id === msg.chat_id && m.message_id === msg.message_id);
                if (idx >= 0) {
                  const next = prev.slice();
                  next[idx] = msg;
                  return next;
                }
                return prev;
              });
            } else if (parsed.chat_id === curChat) {
              void loadMessages(projectId, curChat, curSearch);
            }
          } else if (parsed.type === 'message_deleted') {
            const d = parsed.data as { chat_id?: number; message_id?: number; ephemeral_message_id?: number } | undefined;
            if (d && d.chat_id === curChat) {
              setMessages((prev) =>
                prev.map((m) => {
                  if (
                    (d.message_id && m.message_id === d.message_id) ||
                    (d.ephemeral_message_id && m.ephemeral_message_id === d.ephemeral_message_id)
                  ) {
                    return { ...m, deleted: true };
                  }
                  return m;
                })
              );
            }
          } else if (parsed.type === 'api_request') {
            const req = parsed.data as APIRequestLog;
            setRequests((prev) => [req, ...prev].slice(0, 150));
          } else if (parsed.type === 'update_queued') {
            const upd = parsed.data as UpdateRecord | undefined;
            if (upd) {
              setUpdates((prev) => [upd, ...prev].slice(0, 50));
            }
          } else if (parsed.type === 'webhook_delivery') {
            const wh = parsed.data as WebhookDeliveryRecord | undefined;
            if (wh) {
              setWebhooks((prev) => [wh, ...prev].slice(0, 50));
            }
          } else if (parsed.type === 'chat_action') {
            const d = parsed.data as { action?: string; chat_id?: number };
            if (d?.chat_id === curChat && d.action) {
              setChatAction(d.action);
              setTimeout(() => setChatAction(''), 3000);
            }
          } else if (parsed.type === 'callback_answered') {
            const d = parsed.data as { text?: string; show_alert?: boolean };
            if (d?.text) showToast((d.show_alert ? '[Alert] ' : '') + d.text);
            scheduleWorkspaceRefresh();
          } else if (parsed.type === 'payment_updated' || parsed.type === 'state_reset') {
            scheduleWorkspaceRefresh();
            if (parsed.type === 'state_reset') {
              void loadMessages(projectId, curChat, curSearch);
            }
          }
        } catch {
          // ignore malformed frame
        }
      };
    };

    connect();
    return () => {
      cancelled = true;
      if (reconnectTimer) clearTimeout(reconnectTimer);
      if (wsRefreshTimerRef.current) clearTimeout(wsRefreshTimerRef.current);
      if (ws) ws.close();
    };
  }, [projectId, loadMessages, scheduleWorkspaceRefresh, showToast]);

  // Keyboard shortcuts
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        searchInputRef.current?.focus();
      } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'j') {
        e.preventDefault();
        setShowBottom((v) => !v);
      } else if ((e.metaKey || e.ctrlKey) && e.shiftKey && e.key.toLowerCase() === 'l') {
        e.preventDefault();
        setTheme((t) => (t === 'dark' ? 'light' : 'dark'));
      } else if (e.key === 'Escape') {
        setReplyToId(0);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  const activeBot = useMemo(() => bots.find((b) => b.id === activeBotId) || null, [bots, activeBotId]);
  const activeChat = useMemo(() => chats.find((c) => c.id === activeChatId) || null, [chats, activeChatId]);

  const botCommands = useMemo(() => {
    if (!activeBot?.commands_json) return [] as Array<{ command: string; description: string }>;
    try {
      return JSON.parse(activeBot.commands_json) as Array<{ command: string; description: string }>;
    } catch {
      return [];
    }
  }, [activeBot]);

  const activeReplyKeyboard = useMemo(() => {
    for (let i = messages.length - 1; i >= 0; i--) {
      const rm = messages[i].reply_markup_json;
      if (!rm) continue;
      try {
        const parsed = JSON.parse(rm) as { keyboard?: Array<Array<{ text: string }>>; remove_keyboard?: boolean };
        if (parsed.remove_keyboard) return null;
        if (parsed.keyboard && parsed.keyboard.length > 0) return parsed.keyboard;
      } catch {
        continue;
      }
    }
    return null;
  }, [messages]);

  const filteredRequests = useMemo(
    () =>
      requests.filter((r) => {
        if (reqOnlyErrors && r.ok) return false;
        if (reqMethodFilter && !r.api_method.toLowerCase().includes(reqMethodFilter.toLowerCase())) return false;
        return true;
      }),
    [requests, reqOnlyErrors, reqMethodFilter]
  );

  // Actions
  const handleSendMessage = async (textOverride?: string) => {
    const txt = (textOverride ?? composerText).trim();
    if (!txt || !activeUserId) return;
    try {
      await api.post('/api/v1/messages/send', {
        project_id: projectId,
        bot_id: activeBotId,
        user_id: activeUserId,
        chat_id: activeChatId || activeUserId,
        text: txt,
        reply_to_message_id: replyToId || undefined
      });
      if (!textOverride) setComposerText('');
      setReplyToId(0);
      await loadMessages(projectId, activeChatId || activeUserId, msgSearch);
      chatEndRef.current?.scrollIntoView({ behavior: 'smooth' });
    } catch (err) {
      showToast('Send failed: ' + (err instanceof Error ? err.message : String(err)));
    }
  };

  const handleUploadAndSend = async (file: File) => {
    try {
      const uploaded = await api.upload<{ file_id: string; file_name: string; mime_type: string }>(projectId, file);
      const mediaType = uploaded.mime_type.startsWith('image/') ? 'photo' : 'document';
      await api.post('/api/v1/messages/send', {
        project_id: projectId,
        bot_id: activeBotId,
        user_id: activeUserId,
        chat_id: activeChatId || activeUserId,
        text: '',
        caption: uploaded.file_name,
        media_type: mediaType,
        file_id: uploaded.file_id
      });
      showToast(`Uploaded & sent ${uploaded.file_name}`);
      await loadMessages(projectId, activeChatId || activeUserId, msgSearch);
    } catch (err) {
      showToast('Upload failed: ' + (err instanceof Error ? err.message : String(err)));
    }
  };

  const handleClickButton = async (msg: MessageRecord, btn: InlineButton) => {
    if (btn.url) {
      showToast(`External URL button: ${btn.url}`);
      return;
    }
    try {
      await api.post('/api/v1/buttons/click', {
        project_id: projectId,
        bot_id: activeBotId || msg.bot_id,
        user_id: activeUserId,
        chat_id: msg.chat_id,
        message_id: msg.message_id,
        button_text: btn.text,
        callback_data: btn.callback_data
      });
      showToast(`Sent callback_query: ${btn.callback_data || btn.text}`);
    } catch (err) {
      showToast('Button click failed: ' + (err instanceof Error ? err.message : String(err)));
    }
  };

  const handleSimulatePayment = async (invoiceId: string, status: string) => {
    try {
      const res = await api.post<InvoiceRecord>('/api/v1/payments/simulate', {
        invoice_id: invoiceId,
        user_id: activeUserId,
        status
      });
      showToast(`Payment ${invoiceId}: ${res.status}`);
      await loadWorkspace(projectId);
      await loadMessages(projectId, activeChatId, msgSearch);
    } catch (err) {
      showToast('Payment simulation error: ' + (err instanceof Error ? err.message : String(err)));
    }
  };

  const handleRefundPayment = async (inv: InvoiceRecord) => {
    try {
      await api.post('/api/v1/payments/refund', {
        bot_id: inv.bot_id,
        user_id: inv.user_id || activeUserId,
        telegram_payment_charge_id: inv.telegram_payment_charge_id
      });
      showToast(`Refunded invoice ${inv.id}`);
      await loadWorkspace(projectId);
    } catch (err) {
      showToast('Refund failed: ' + (err instanceof Error ? err.message : String(err)));
    }
  };

  const handleVotePoll = async (pollId: string, optionIndex: number) => {
    try {
      await api.post('/api/v1/polls/vote', { poll_id: pollId, user_id: activeUserId, option_ids: [optionIndex] });
      await loadMessages(projectId, activeChatId, msgSearch);
    } catch (err) {
      showToast('Poll vote error: ' + (err instanceof Error ? err.message : String(err)));
    }
  };

  const handleToggleChecklistTask = async (chatId: number, messageId: number, taskId: number) => {
    try {
      await api.post('/api/v1/checklists/toggle', {
        chat_id: chatId,
        message_id: messageId,
        task_id: taskId,
        user_id: activeUserId
      });
      await loadMessages(projectId, activeChatId, msgSearch);
    } catch (err) {
      showToast('Checklist toggle error: ' + (err instanceof Error ? err.message : String(err)));
    }
  };

  const handlePurchasePaidMedia = async (chatId: number, messageId: number) => {
    try {
      await api.post('/api/v1/paid-media/purchase', {
        chat_id: chatId,
        message_id: messageId,
        user_id: activeUserId
      });
      showToast('Unlocked paid media (virtual Stars deducted)');
      await loadWorkspace(projectId);
      await loadMessages(projectId, activeChatId, msgSearch);
    } catch (err) {
      showToast('Paid media unlock failed: ' + (err instanceof Error ? err.message : String(err)));
    }
  };

  const copyText = (txt: string, label: string) => {
    navigator.clipboard?.writeText(txt).then(() => showToast(`Copied ${label}`)).catch(() => showToast(label + ': ' + txt));
  };

  const startDrag = (axis: 'x-left' | 'x-right' | 'y-bottom') => (e: React.MouseEvent) => {
    e.preventDefault();
    const startX = e.clientX;
    const startY = e.clientY;
    const origLeft = leftWidth;
    const origRight = rightWidth;
    const origBottom = bottomHeight;
    const onMove = (ev: MouseEvent) => {
      if (axis === 'x-left') setLeftWidth(Math.max(220, Math.min(460, origLeft + (ev.clientX - startX))));
      if (axis === 'x-right') setRightWidth(Math.max(260, Math.min(560, origRight - (ev.clientX - startX))));
      if (axis === 'y-bottom') setBottomHeight(Math.max(110, Math.min(420, origBottom - (ev.clientY - startY))));
    };
    const onUp = () => {
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    };
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  };

  return (
    <div className="shell">
      {/* Top Bar */}
      <header className="topbar" role="banner">
        <div className="topbar-group">
          <div className="brand">
            <span className="brand-mark">N</span>
            <span>Nero Sandbox</span>
          </div>
          <select
            aria-label="Active project"
            value={projectId}
            onChange={(e) => setProjectId(e.target.value)}
          >
            {projects.map((p) => (
              <option key={p.id} value={p.id}>{p.name}</option>
            ))}
          </select>
          <select
            aria-label="Active bot"
            value={activeBotId}
            onChange={(e) => setActiveBotId(Number(e.target.value))}
          >
            {bots.map((b) => (
              <option key={b.id} value={b.id}>@{b.username}</option>
            ))}
          </select>
          {activeBot && (
            <button
              className="sm mono"
              title="Copy local Bot API URL"
              onClick={() => copyText(`${baseUrl}/bot${activeBot.token}`, 'Bot API URL')}
            >
              Copy API URL
            </button>
          )}
        </div>

        <div className="topbar-group">
          <span className="mono" style={{ color: 'var(--text-muted)' }}>
            <span className={`ws-dot ${wsConnected ? 'on' : 'off'}`} /> {wsConnected ? 'Live' : 'Offline'}
          </span>
          <button
            className="sm"
            onClick={async () => {
              const snap = await api.post<SnapshotRecord>('/api/v1/snapshots', { project_id: projectId });
              showToast(`Snapshot created: ${snap.name}`);
              await loadWorkspace(projectId);
            }}
          >
            Snapshot
          </button>
          <button
            className="sm danger"
            onClick={async () => {
              await api.post('/api/v1/reset', { project_id: projectId, keep_entities: true });
              showToast('Cleared messages, updates & logs');
              await loadWorkspace(projectId);
              await loadMessages(projectId, activeChatId, msgSearch);
            }}
          >
            Reset State
          </button>
          <button className="sm" onClick={() => setShowBottom((v) => !v)} title="Toggle bottom panel (Ctrl+J)">
            {showBottom ? 'Hide Logs' : 'Show Logs'}
          </button>
          <button
            className="sm"
            onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
            title="Toggle theme (Ctrl+Shift+L)"
          >
            {theme === 'dark' ? 'Light' : 'Dark'}
          </button>
        </div>
      </header>

      {errorBanner && (
        <div style={{ background: 'rgba(239,68,68,0.16)', color: 'var(--err)', padding: '6px 12px', borderBottom: '1px solid var(--border)' }}>
          Backend error: {errorBanner}
        </div>
      )}

      {/* Mobile Pane Switcher */}
      <nav className="mobile-nav" aria-label="Mobile view selector">
        <button className={mobilePane === 'left' ? 'primary' : ''} onClick={() => setMobilePane('left')}>Workspace</button>
        <button className={mobilePane === 'center' ? 'primary' : ''} onClick={() => setMobilePane('center')}>Chat</button>
        <button className={mobilePane === 'right' ? 'primary' : ''} onClick={() => setMobilePane('right')}>Inspector</button>
      </nav>

      {/* Main 3-Pane IDE */}
      <div className="workspace">
        {/* Left Sidebar */}
        <aside className={`panel-left ${mobilePane !== 'left' ? 'hide-mobile' : ''}`} style={{ width: leftWidth }} aria-label="Workspace sidebar">
          <div className="tabs">
            {(['chats', 'bots', 'users', 'payments', 'faults', 'scenarios', 'settings'] as LeftTab[]).map((t) => (
              <button key={t} className={`tab ${leftTab === t ? 'active' : ''}`} onClick={() => setLeftTab(t)}>
                {t[0].toUpperCase() + t.slice(1)}
              </button>
            ))}
          </div>

          <div className="scroll-body">
            {loading && <div className="empty-state">Loading workspace...</div>}

            {!loading && leftTab === 'chats' && (
              <>
                <div className="section-head"><span>Chats ({chats.length})</span></div>
                {chats.map((c) => (
                  <div
                    key={c.id}
                    className={`list-item ${activeChatId === c.id ? 'selected' : ''}`}
                    onClick={() => { setActiveChatId(c.id); setMobilePane('center'); }}
                  >
                    <div className="list-item-row">
                      <strong>{c.title || c.username || `Chat ${c.id}`}</strong>
                      <span className="badge">{c.type}</span>
                    </div>
                    <div className="mono" style={{ color: 'var(--text-muted)' }}>id: {c.id}</div>
                  </div>
                ))}

                <div className="section-head" style={{ marginTop: 12 }}><span>Create Group / Channel</span></div>
                <div className="form-box">
                  <select value={newChatType} onChange={(e) => setNewChatType(e.target.value as 'group' | 'supergroup' | 'channel')}>
                    <option value="group">Group</option>
                    <option value="supergroup">Supergroup</option>
                    <option value="channel">Channel</option>
                  </select>
                  <input placeholder="Chat title" value={newChatTitle} onChange={(e) => setNewChatTitle(e.target.value)} />
                  <button
                    className="primary sm"
                    onClick={async () => {
                      if (!newChatTitle.trim()) return;
                      const created = await api.post<ChatRecord>('/api/v1/chats', {
                        project_id: projectId,
                        type: newChatType,
                        title: newChatTitle.trim(),
                        owner_user_id: activeUserId,
                        bot_id: activeBotId,
                        bot_is_admin: true
                      });
                      setNewChatTitle('');
                      setActiveChatId(created.id);
                      await loadWorkspace(projectId);
                    }}
                  >
                    Create Chat
                  </button>
                </div>

                {activeChat && activeChat.type === 'group' && !activeChat.migrated_to_chat_id && (
                  <div className="form-box" style={{ marginTop: 8 }}>
                    <button
                      className="sm"
                      onClick={async () => {
                        const res = await api.post<{ new_chat: ChatRecord }>(`/api/v1/chats/${activeChat.id}/migrate`);
                        showToast(`Migrated group to supergroup ${res.new_chat.id}`);
                        setActiveChatId(res.new_chat.id);
                        await loadWorkspace(projectId);
                      }}
                    >
                      Upgrade Group → Supergroup
                    </button>
                  </div>
                )}

                {activeChat && activeChat.type !== 'private' && (
                  <>
                    <div className="section-head"><span>Chat Members ({chatMembers.length})</span></div>
                    {chatMembers.map((m) => (
                      <div key={m.user_id} className="list-item">
                        <div className="list-item-row">
                          <span className="mono">#{m.user_id}</span>
                          <span className="badge accent">{m.status}</span>
                        </div>
                        <div className="form-row" style={{ marginTop: 4 }}>
                          <button
                            className="sm"
                            onClick={async () => {
                              await api.put(`/api/v1/chats/${activeChat.id}/members`, {
                                ...m,
                                status: m.status === 'administrator' ? 'member' : 'administrator',
                                can_delete_messages: m.status !== 'administrator',
                                can_pin_messages: m.status !== 'administrator',
                                can_restrict_members: m.status !== 'administrator',
                                can_post_messages: m.status !== 'administrator'
                              });
                              await loadMessages(projectId, activeChat.id, msgSearch);
                            }}
                          >
                            {m.status === 'administrator' ? 'Demote' : 'Make Admin'}
                          </button>
                          <button
                            className="sm danger"
                            onClick={async () => {
                              await api.del(`/api/v1/chats/${activeChat.id}/members?user_id=${m.user_id}`);
                              await loadMessages(projectId, activeChat.id, msgSearch);
                            }}
                          >
                            Remove
                          </button>
                        </div>
                      </div>
                    ))}
                  </>
                )}
              </>
            )}

            {!loading && leftTab === 'bots' && (
              <>
                <div className="section-head"><span>Simulated Bots ({bots.length})</span></div>
                {bots.map((b) => (
                  <div key={b.id} className={`list-item ${activeBotId === b.id ? 'selected' : ''}`} onClick={() => setActiveBotId(b.id)}>
                    <div className="list-item-row">
                      <strong>@{b.username}</strong>
                      <span className="badge ok">{b.star_balance} XTR</span>
                    </div>
                    <div className="mono" style={{ color: 'var(--text-muted)', marginTop: 2 }}>{b.token}</div>
                    <div className="form-row" style={{ marginTop: 6 }}>
                      <button className="sm" onClick={(e) => { e.stopPropagation(); copyText(b.token, 'Token'); }}>Copy Token</button>
                      <button
                        className="sm"
                        onClick={async (e) => {
                          e.stopPropagation();
                          await api.patch(`/api/v1/bots/${b.id}`, { privacy_mode: !b.privacy_mode });
                          await loadWorkspace(projectId);
                        }}
                      >
                        Privacy: {b.privacy_mode ? 'ON' : 'OFF'}
                      </button>
                    </div>
                  </div>
                ))}

                <div className="section-head" style={{ marginTop: 12 }}><span>New Simulated Bot</span></div>
                <div className="form-box">
                  <input placeholder="username (e.g. shop_bot)" value={newBotUser} onChange={(e) => setNewBotUser(e.target.value)} />
                  <input placeholder="Display name" value={newBotName} onChange={(e) => setNewBotName(e.target.value)} />
                  <button
                    className="primary sm"
                    onClick={async () => {
                      if (!newBotUser.trim()) return;
                      await api.post('/api/v1/bots', { project_id: projectId, username: newBotUser.trim(), first_name: newBotName.trim() || newBotUser.trim() });
                      setNewBotUser('');
                      setNewBotName('');
                      await loadWorkspace(projectId);
                    }}
                  >
                    Create Bot
                  </button>
                </div>
              </>
            )}

            {!loading && leftTab === 'users' && (
              <>
                <div className="section-head"><span>Virtual Personas ({users.length})</span></div>
                {users.map((u) => (
                  <div
                    key={u.id}
                    className={`list-item ${activeUserId === u.id ? 'selected' : ''}`}
                    onClick={() => {
                      setActiveUserId(u.id);
                      if (chats.some((c) => c.id === u.id)) setActiveChatId(u.id);
                    }}
                  >
                    <div className="list-item-row">
                      <strong>{u.first_name} {u.last_name}</strong>
                      <span className="badge">{u.star_balance}★</span>
                    </div>
                    <div className="list-item-row" style={{ marginTop: 3 }}>
                      <span className="mono" style={{ color: 'var(--text-muted)' }}>
                        {u.username ? '@' + u.username : '(no username)'} · #{u.id}
                      </span>
                      <div>
                        {u.is_premium && <span className="badge accent">PRO</span>}{' '}
                        {u.is_banned && <span className="badge err">BAN</span>}
                      </div>
                    </div>
                    <div className="form-row" style={{ marginTop: 5 }}>
                      <button
                        className="sm"
                        onClick={async (e) => {
                          e.stopPropagation();
                          await api.patch(`/api/v1/users/${u.id}`, { is_banned: !u.is_banned });
                          await loadWorkspace(projectId);
                        }}
                      >
                        {u.is_banned ? 'Unban' : 'Ban'}
                      </button>
                      <button
                        className="sm"
                        onClick={async (e) => {
                          e.stopPropagation();
                          await api.patch(`/api/v1/users/${u.id}`, { is_premium: !u.is_premium });
                          await loadWorkspace(projectId);
                        }}
                      >
                        {u.is_premium ? 'Unset Pro' : 'Set Pro'}
                      </button>
                    </div>
                  </div>
                ))}

                <div className="section-head" style={{ marginTop: 12 }}><span>Add Virtual User</span></div>
                <div className="form-box">
                  <input placeholder="First name" value={newUserFirst} onChange={(e) => setNewUserFirst(e.target.value)} />
                  <input placeholder="Username (optional)" value={newUserName} onChange={(e) => setNewUserName(e.target.value)} />
                  <label style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                    <input type="checkbox" checked={newUserPremium} onChange={(e) => setNewUserPremium(e.target.checked)} />
                    Telegram Premium
                  </label>
                  <button
                    className="primary sm"
                    onClick={async () => {
                      if (!newUserFirst.trim()) return;
                      await api.post('/api/v1/users', {
                        project_id: projectId,
                        first_name: newUserFirst.trim(),
                        username: newUserName.trim(),
                        is_premium: newUserPremium
                      });
                      setNewUserFirst('');
                      setNewUserName('');
                      await loadWorkspace(projectId);
                    }}
                  >
                    Create User
                  </button>
                </div>
              </>
            )}

            {!loading && leftTab === 'payments' && (
              <>
                <div className="section-head"><span>Virtual Invoices & Stars ({invoices.length})</span></div>
                {invoices.length === 0 && <div className="empty-state">No invoices yet. Call sendInvoice or createInvoiceLink from your bot.</div>}
                {invoices.map((inv) => (
                  <div key={inv.id} className="list-item">
                    <div className="list-item-row">
                      <strong>{inv.title}</strong>
                      <span className={`badge ${inv.status === 'paid' ? 'ok' : inv.status === 'failed' ? 'err' : 'warn'}`}>{inv.status}</span>
                    </div>
                    <div className="mono" style={{ color: 'var(--text-muted)' }}>
                      {inv.total_amount} {inv.currency} · {inv.payload}
                    </div>
                    <div className="form-row" style={{ marginTop: 6 }}>
                      <button className="sm primary" onClick={() => handleSimulatePayment(inv.id, 'success')}>Pay</button>
                      <button className="sm" onClick={() => handleSimulatePayment(inv.id, 'failed')}>Fail</button>
                      <button className="sm" onClick={() => handleSimulatePayment(inv.id, 'cancelled')}>Cancel</button>
                      {inv.status === 'paid' && inv.currency === 'XTR' && (
                        <button className="sm danger" onClick={() => handleRefundPayment(inv)}>Refund</button>
                      )}
                    </div>
                  </div>
                ))}
              </>
            )}

            {!loading && leftTab === 'faults' && (
              <>
                <div className="section-head"><span>Fault Injection ({faults.length})</span></div>
                <div className="form-box">
                  <select value={newFaultType} onChange={(e) => setNewFaultType(e.target.value)}>
                    {['http_400', 'http_401', 'http_403', 'http_429', 'http_500', 'http_502', 'http_503', 'http_504', 'rate_limit', 'network_delay', 'timeout', 'connection_reset', 'duplicate_update', 'out_of_order_update', 'dropped_update', 'webhook_failure', 'invalid_api_response'].map((ft) => (
                      <option key={ft} value={ft}>{ft}</option>
                    ))}
                  </select>
                  <input placeholder="Method filter (optional, e.g. sendMessage)" value={newFaultMethod} onChange={(e) => setNewFaultMethod(e.target.value)} />
                  <input placeholder="Max hits (0 = unlimited)" value={newFaultCount} onChange={(e) => setNewFaultCount(e.target.value)} />
                  <button
                    className="primary sm"
                    onClick={async () => {
                      await api.post('/api/v1/faults', {
                        type: newFaultType,
                        method: newFaultMethod.trim(),
                        max_count: Number(newFaultCount) || 0,
                        retry_after: 2,
                        delay_ms: 400
                      });
                      showToast(`Enabled fault: ${newFaultType}`);
                      await loadWorkspace(projectId);
                    }}
                  >
                    Enable Fault
                  </button>
                </div>

                <div className="form-row" style={{ marginBottom: 8 }}>
                  <input value={faultSeed} onChange={(e) => setFaultSeed(e.target.value)} placeholder="Random seed" />
                  <button
                    className="sm"
                    onClick={async () => {
                      await api.post('/api/v1/faults/seed', { seed: Number(faultSeed) || 42 });
                      showToast(`Seed set to ${faultSeed}`);
                    }}
                  >
                    Set Seed
                  </button>
                </div>

                {faults.map((f) => (
                  <div key={f.id} className="list-item">
                    <div className="list-item-row">
                      <strong className="mono">{f.type}</strong>
                      <span className="badge warn">hits: {f.hit_count}</span>
                    </div>
                    <div className="list-item-row" style={{ marginTop: 4 }}>
                      <span className="mono" style={{ color: 'var(--text-muted)' }}>{f.method || 'all methods'}</span>
                      <button className="sm danger" onClick={async () => { await api.del(`/api/v1/faults/${f.id}`); await loadWorkspace(projectId); }}>
                        Disable
                      </button>
                    </div>
                  </div>
                ))}
              </>
            )}

            {!loading && leftTab === 'scenarios' && (
              <>
                <div className="section-head"><span>Automated Scenarios</span></div>
                <div className="form-box">
                  <input value={scenarioName} onChange={(e) => setScenarioName(e.target.value)} placeholder="Scenario name" />
                  <textarea
                    className="mono"
                    rows={9}
                    value={scenarioDraft}
                    onChange={(e) => setScenarioDraft(e.target.value)}
                  />
                  <div className="form-row">
                    <button
                      className="sm"
                      onClick={async () => {
                        await api.post('/api/v1/scenarios', { project_id: projectId, name: scenarioName, format: 'yaml', content: scenarioDraft });
                        showToast('Scenario saved');
                        await loadWorkspace(projectId);
                      }}
                    >
                      Save
                    </button>
                    <button
                      className="sm primary"
                      onClick={async () => {
                        try {
                          const res = await api.post<{ passed: boolean; scenario_name: string }>('/api/v1/scenarios/run', { project_id: projectId, content: scenarioDraft });
                          showToast(`${res.scenario_name}: ${res.passed ? 'PASSED' : 'FAILED'}`);
                          setBottomTab('tests');
                          setShowBottom(true);
                          await loadWorkspace(projectId);
                        } catch (err) {
                          showToast('Run error: ' + (err instanceof Error ? err.message : String(err)));
                        }
                      }}
                    >
                      Run Now
                    </button>
                  </div>
                </div>
                {scenarios.map((sc) => (
                  <div key={sc.id} className="list-item" onClick={() => { setScenarioName(sc.name); setScenarioDraft(sc.content); }}>
                    <strong>{sc.name}</strong>
                    <div className="mono" style={{ color: 'var(--text-muted)' }}>{sc.format}</div>
                  </div>
                ))}
              </>
            )}

            {!loading && leftTab === 'settings' && (
              <>
                <div className="section-head"><span>Strict Telegram Fidelity</span></div>
                {fidelity && (
                  <div className="form-box">
                    <div className="form-row">
                      <button
                        className="sm primary"
                        onClick={async () => {
                          const r = await api.post<{ fidelity: FidelityConfig }>('/api/v1/fidelity', { preset: 'strict' });
                          setFidelity(r.fidelity);
                          showToast('Strict Telegram Mode enabled');
                        }}
                      >
                        Strict Preset
                      </button>
                      <button
                        className="sm"
                        onClick={async () => {
                          const r = await api.post<{ fidelity: FidelityConfig }>('/api/v1/fidelity', { preset: 'default' });
                          setFidelity(r.fidelity);
                          showToast('Default Fidelity restored');
                        }}
                      >
                        Default Preset
                      </button>
                    </div>
                    {([
                      ['parse_mode_strict', 'Strict HTML / MarkdownV2'],
                      ['enforce_limits', 'Hard Limits (64B cb, 1024 cap, XTR)'],
                      ['enforce_initiate_rule', 'Block Uninitiated DM (403)'],
                      ['enforce_rate_limits', 'Real Flood Limits (429)'],
                      ['enforce_48h_delete_window', '48h Delete Window'],
                      ['enforce_allowed_updates_defaults', 'Strict allowed_updates'],
                      ['enforce_concurrent_poller_lock', 'Concurrent Poller Lock (409)'],
                      ['realistic_64bit_ids', '64-bit User IDs (> 2^31)']
                    ] as Array<[keyof FidelityConfig, string]>).map(([k, label]) => (
                      <label key={k} style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12 }}>
                        <input
                          type="checkbox"
                          checked={Boolean(fidelity[k])}
                          onChange={async (e) => {
                            const r = await api.post<{ fidelity: FidelityConfig }>('/api/v1/fidelity', { [k]: e.target.checked });
                            setFidelity(r.fidelity);
                          }}
                        />
                        {label}
                      </label>
                    ))}
                  </div>
                )}

                <div className="section-head"><span>New Project</span></div>
                <div className="form-box">
                  <input placeholder="Project name" value={newProjectName} onChange={(e) => setNewProjectName(e.target.value)} />
                  <button
                    className="primary sm"
                    onClick={async () => {
                      if (!newProjectName.trim()) return;
                      const created = await api.post<Project>('/api/v1/projects', { name: newProjectName.trim() });
                      setNewProjectName('');
                      setProjectId(created.id);
                      await loadWorkspace(created.id);
                    }}
                  >
                    Create Project
                  </button>
                </div>

                <div className="section-head"><span>Snapshots ({snapshots.length})</span></div>
                {snapshots.map((sn) => (
                  <div key={sn.id} className="list-item">
                    <div className="list-item-row">
                      <strong>{sn.name}</strong>
                      <button
                        className="sm"
                        onClick={async () => {
                          await api.post('/api/v1/snapshots/restore', { snapshot_id: sn.id });
                          showToast(`Restored ${sn.name}`);
                          await loadWorkspace(projectId);
                        }}
                      >
                        Restore
                      </button>
                    </div>
                    <div className="mono" style={{ color: 'var(--text-muted)' }}>{sn.size_bytes} bytes</div>
                  </div>
                ))}
              </>
            )}
          </div>
        </aside>

        <div className="resizer-v" onMouseDown={startDrag('x-left')} />

        {/* Center Chat Simulator */}
        <main className={`panel-center ${mobilePane !== 'center' ? 'hide-mobile' : ''}`} aria-label="Chat simulator">
          <div className="chat-header">
            <div className="topbar-group">
              <strong>{activeChat ? (activeChat.title || activeChat.username || `Chat ${activeChat.id}`) : 'No Chat Selected'}</strong>
              {activeChat && <span className="badge">{activeChat.type}</span>}
              {chatAction && <span className="badge accent">{chatAction}...</span>}
            </div>
            <div className="topbar-group">
              <label style={{ color: 'var(--text-muted)', fontSize: 11.5 }}>As:</label>
              <select aria-label="Sending persona" value={activeUserId} onChange={(e) => setActiveUserId(Number(e.target.value))}>
                {users.map((u) => (
                  <option key={u.id} value={u.id}>{u.first_name} ({u.username ? '@' + u.username : '#' + u.id})</option>
                ))}
              </select>
              <input
                ref={searchInputRef}
                style={{ width: 150 }}
                placeholder="Search (Ctrl+K)"
                value={msgSearch}
                onChange={(e) => setMsgSearch(e.target.value)}
              />
            </div>
          </div>

          <div className="chat-messages">
            {messages.length === 0 && (
              <div className="empty-state">
                No messages yet. Send <span className="mono">/start</span> below to test your connected bot.
              </div>
            )}

            {messages.map((m) => {
              let parsedPayload: {
                is_ephemeral?: boolean;
                ephemeral_message_id?: number;
                receiver_user?: { id: number; first_name?: string; username?: string };
                rich_message?: RichMessageData;
                widget?: WidgetData;
                checklist?: ChecklistData;
                paid_media?: PaidMediaInfoData;
                dice?: DiceData;
                venue?: VenueData;
                poll?: PollData;
                invoice?: { title: string; description: string; currency: string; total_amount: number };
                reply_markup?: { inline_keyboard?: InlineButton[][] };
                reply_to_message?: { message_id: number; text?: string };
              } = {};
              try {
                parsedPayload = JSON.parse(m.payload_json);
              } catch {
                // ignore
              }
              const inlineKb = parsedPayload.reply_markup?.inline_keyboard;
              const matchedInvoice = m.media_type === 'invoice' ? invoices.find((inv) => inv.message_id === m.message_id && inv.chat_id === m.chat_id) : undefined;
              const isEphemeral = Boolean(m.is_ephemeral || parsedPayload.is_ephemeral);
              const ephemTarget = m.receiver_user_id || parsedPayload.receiver_user?.id;

              return (
                <div key={m.id} className={`msg-wrap ${m.is_from_bot ? 'bot' : 'user'}`}>
                  <div className={`msg-bubble ${m.deleted ? 'deleted' : ''} ${isEphemeral ? 'ephemeral' : ''}`}>
                    {isEphemeral && (
                      <div style={{ marginBottom: 4 }}>
                        <span className="badge warn">
                          Ephemeral{ephemTarget ? ` → User #${ephemTarget}` : ''}
                        </span>
                      </div>
                    )}
                    {parsedPayload.reply_to_message && (
                      <div style={{ borderLeft: '2px solid var(--accent)', paddingLeft: 6, marginBottom: 4, fontSize: 11.5, color: 'var(--text-secondary)' }}>
                        Reply to #{parsedPayload.reply_to_message.message_id}: {parsedPayload.reply_to_message.text?.slice(0, 60)}
                      </div>
                    )}
                    {m.deleted ? '[Message deleted]' : (
                      <>
                        {parsedPayload.rich_message && Array.isArray(parsedPayload.rich_message.blocks) ? (
                          <div className="rich-doc">
                            <span className="badge accent" style={{ alignSelf: 'flex-start' }}>
                              Rich Message ({parsedPayload.rich_message.format})
                            </span>
                            {parsedPayload.rich_message.blocks.map((blk, bIdx) => renderRichBlock(blk, bIdx))}
                          </div>
                        ) : (
                          m.text && !parsedPayload.checklist && !parsedPayload.widget && !parsedPayload.dice && !parsedPayload.venue && <div>{m.text}</div>
                        )}
                        {m.file_id && (
                          <div style={{ marginTop: 4 }}>
                            <span className="badge accent">{m.media_type || 'file'}</span>{' '}
                            <a href={`/api/v1/files/${m.file_id}`} target="_blank" rel="noreferrer" style={{ color: 'var(--accent)' }}>
                              Download ({m.file_id.slice(0, 16)})
                            </a>
                          </div>
                        )}
                        {m.caption && <div style={{ marginTop: 4 }}>{m.caption}</div>}
                      </>
                    )}

                    {/* HTML Widget Card (Bot API 10.4) */}
                    {parsedPayload.widget && !m.deleted && (
                      <div className="widget-card">
                        <div className="list-item-row">
                          <strong>{parsedPayload.widget.title || 'Interactive Widget'}</strong>
                          <span className="badge accent">HTML Widget</span>
                        </div>
                        <iframe
                          className="widget-frame"
                          title={parsedPayload.widget.title || parsedPayload.widget.id}
                          sandbox=""
                          srcDoc={parsedPayload.widget.html}
                          style={{ height: parsedPayload.widget.height || 140 }}
                        />
                      </div>
                    )}

                    {/* Interactive Checklist Card (Bot API 9.x / 10.2) */}
                    {parsedPayload.checklist && !m.deleted && (
                      <div className="checklist-card">
                        <div className="list-item-row" style={{ marginBottom: 4 }}>
                          <strong>{parsedPayload.checklist.title}</strong>
                          <span className="badge accent">Checklist</span>
                        </div>
                        {parsedPayload.checklist.tasks.map((task) => {
                          const done = Boolean(task.completion_date && task.completion_date > 0);
                          return (
                            <label key={task.id} className={`checklist-task ${done ? 'done' : ''}`}>
                              <input
                                type="checkbox"
                                checked={done}
                                onChange={() => void handleToggleChecklistTask(m.chat_id, m.message_id, task.id)}
                              />
                              <span>{task.text}</span>
                            </label>
                          );
                        })}
                      </div>
                    )}

                    {/* Paid Media Card (Bot API 7.6+) */}
                    {parsedPayload.paid_media && !m.deleted && (
                      <div className="paid-media-card">
                        <div className="list-item-row">
                          <strong>Paid Media ({parsedPayload.paid_media.paid_media.length} items)</strong>
                          <span className="badge warn">{parsedPayload.paid_media.star_count} XTR</span>
                        </div>
                        <button
                          className="sm primary"
                          style={{ marginTop: 6, width: '100%' }}
                          onClick={() => void handlePurchasePaidMedia(m.chat_id, m.message_id)}
                        >
                          Unlock ({parsedPayload.paid_media.star_count} ★)
                        </button>
                      </div>
                    )}

                    {/* Dice */}
                    {parsedPayload.dice && !m.deleted && (
                      <div style={{ fontSize: 15 }}>
                        <span>{parsedPayload.dice.emoji}</span>{' '}
                        <span className="badge">Result: {parsedPayload.dice.value}</span>
                      </div>
                    )}

                    {/* Venue */}
                    {parsedPayload.venue && !m.deleted && (
                      <div>
                        <strong>{parsedPayload.venue.title}</strong>
                        <div style={{ fontSize: 12, color: 'var(--text-secondary)' }}>{parsedPayload.venue.address}</div>
                      </div>
                    )}

                    {/* Poll Card */}
                    {parsedPayload.poll && !m.deleted && (
                      <div className="poll-card">
                        <strong>{parsedPayload.poll.question}</strong>
                        <div className="mono" style={{ color: 'var(--text-muted)', marginBottom: 4 }}>
                          {parsedPayload.poll.type} · {parsedPayload.poll.total_voter_count} votes {parsedPayload.poll.is_closed ? '(closed)' : ''}
                        </div>
                        {parsedPayload.poll.options.map((opt, idx) => (
                          <button
                            key={idx}
                            className="poll-opt sm"
                            disabled={parsedPayload.poll?.is_closed}
                            onClick={() => handleVotePoll(parsedPayload.poll!.id, idx)}
                          >
                            <span>{opt.text}</span>
                            <span className="mono">{opt.voter_count}</span>
                          </button>
                        ))}
                      </div>
                    )}

                    {/* Invoice Card */}
                    {parsedPayload.invoice && !m.deleted && (
                      <div className="invoice-card">
                        <div className="list-item-row">
                          <strong>{parsedPayload.invoice.title}</strong>
                          <span className="badge ok">{parsedPayload.invoice.total_amount} {parsedPayload.invoice.currency}</span>
                        </div>
                        <div style={{ color: 'var(--text-secondary)', fontSize: 12, margin: '4px 0' }}>
                          {parsedPayload.invoice.description}
                        </div>
                        {matchedInvoice && (
                          <div className="form-row" style={{ marginTop: 6 }}>
                            <button className="sm primary" onClick={() => handleSimulatePayment(matchedInvoice.id, 'success')}>Pay (Success)</button>
                            <button className="sm" onClick={() => handleSimulatePayment(matchedInvoice.id, 'failed')}>Fail</button>
                            <button className="sm" onClick={() => handleSimulatePayment(matchedInvoice.id, 'cancelled')}>Cancel</button>
                          </div>
                        )}
                      </div>
                    )}
                  </div>

                  {/* Inline Keyboard */}
                  {inlineKb && !m.deleted && (
                    <div className="inline-kb">
                      {inlineKb.map((row, rIdx) => (
                        <div key={rIdx} className="inline-kb-row">
                          {row.map((btn, bIdx) => (
                            <button key={bIdx} className="inline-kb-btn" onClick={() => handleClickButton(m, btn)}>
                              {btn.text}
                            </button>
                          ))}
                        </div>
                      ))}
                    </div>
                  )}

                  <div className="msg-meta">
                    <span className="mono">#{m.message_id}</span>
                    <span>{m.is_from_bot ? 'Bot' : `User ${m.from_user_id}`}</span>
                    {m.edited && <span>edited</span>}
                    {!m.deleted && (
                      <button className="ghost sm" style={{ padding: '0 4px' }} onClick={() => setReplyToId(m.message_id)}>
                        Reply
                      </button>
                    )}
                  </div>
                </div>
              );
            })}
            <div ref={chatEndRef} />
          </div>

          <div className="chat-composer">
            {replyToId > 0 && (
              <div className="list-item-row" style={{ fontSize: 11.5, color: 'var(--accent)' }}>
                <span>Replying to message #{replyToId}</span>
                <button className="ghost sm" onClick={() => setReplyToId(0)}>Cancel</button>
              </div>
            )}
            {botCommands.length > 0 && (
              <div className="reply-kb">
                {botCommands.map((c) => (
                  <button key={c.command} className="sm mono" title={c.description} onClick={() => handleSendMessage('/' + c.command)}>
                    /{c.command}
                  </button>
                ))}
              </div>
            )}
            {activeReplyKeyboard && (
              <div className="reply-kb">
                {activeReplyKeyboard.flat().map((kb, idx) => (
                  <button key={idx} className="sm" onClick={() => handleSendMessage(kb.text)}>{kb.text}</button>
                ))}
              </div>
            )}
            <div className="composer-row">
              <input
                ref={fileInputRef}
                type="file"
                style={{ display: 'none' }}
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) void handleUploadAndSend(f);
                  e.target.value = '';
                }}
              />
              <button onClick={() => fileInputRef.current?.click()} title="Attach file">File</button>
              <input
                className="composer-input"
                aria-label="Message input"
                placeholder="Type a message or /command..."
                value={composerText}
                onChange={(e) => setComposerText(e.target.value)}
                onKeyDown={(e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); void handleSendMessage(); } }}
              />
              <button className="primary" onClick={() => void handleSendMessage()}>Send</button>
            </div>
          </div>
        </main>

        <div className="resizer-v" onMouseDown={startDrag('x-right')} />

        {/* Right API Inspector Panel */}
        <aside className={`panel-right ${mobilePane !== 'right' ? 'hide-mobile' : ''}`} style={{ width: rightWidth }} aria-label="API Inspector">
          <div className="tabs">
            {(['inspector', 'updates', 'callbacks', 'status'] as RightTab[]).map((t) => (
              <button key={t} className={`tab ${rightTab === t ? 'active' : ''}`} onClick={() => setRightTab(t)}>
                {t[0].toUpperCase() + t.slice(1)}
              </button>
            ))}
          </div>

          <div className="scroll-body">
            {rightTab === 'inspector' && (
              <>
                <div className="form-row" style={{ marginBottom: 8 }}>
                  <input placeholder="Filter method..." value={reqMethodFilter} onChange={(e) => setReqMethodFilter(e.target.value)} />
                  <label style={{ flex: 'none', display: 'flex', alignItems: 'center', gap: 4 }}>
                    <input type="checkbox" checked={reqOnlyErrors} onChange={(e) => setReqOnlyErrors(e.target.checked)} />
                    Errors
                  </label>
                  <a
                    href={`/api/v1/inspector/export?project_id=${encodeURIComponent(projectId)}`}
                    style={{ flex: 'none', color: 'var(--accent)', fontSize: 11.5 }}
                  >
                    Export
                  </a>
                </div>

                {selectedReq && (
                  <div className="form-box">
                    <div className="list-item-row">
                      <strong className="mono">{selectedReq.http_method} {selectedReq.api_method}</strong>
                      <button className="sm" onClick={() => copyText(prettyJSON(selectedReq), 'Request JSON')}>Copy JSON</button>
                    </div>
                    <div className="mono" style={{ color: 'var(--text-muted)' }}>
                      HTTP {selectedReq.status_code} · {selectedReq.duration_ms}ms {selectedReq.fault_injected ? `· fault: ${selectedReq.fault_injected}` : ''}
                    </div>
                    <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>Request Body</div>
                    <pre className="json-pre">{prettyJSON(selectedReq.request_body || '{}')}</pre>
                    <div style={{ fontSize: 11, color: 'var(--text-muted)' }}>Response Body</div>
                    <pre className="json-pre">{prettyJSON(selectedReq.response_body || '{}')}</pre>
                  </div>
                )}

                {filteredRequests.length === 0 && <div className="empty-state">No Bot API calls captured yet.</div>}
                {filteredRequests.map((r) => (
                  <div
                    key={r.id}
                    className={`list-item ${selectedReq?.id === r.id ? 'selected' : ''}`}
                    onClick={() => setSelectedReq(r)}
                  >
                    <div className="list-item-row">
                      <strong className="mono">{r.api_method}</strong>
                      <span className={`badge ${r.ok ? 'ok' : 'err'}`}>{r.status_code} · {r.duration_ms}ms</span>
                    </div>
                    {r.error_message && <div style={{ color: 'var(--err)', fontSize: 11.5, marginTop: 2 }}>{r.error_message}</div>}
                  </div>
                ))}
              </>
            )}

            {rightTab === 'updates' && (
              <>
                <div className="section-head"><span>Inject Raw Update</span></div>
                <div className="form-box">
                  <textarea className="mono" rows={4} value={injectUpdateDraft} onChange={(e) => setInjectUpdateDraft(e.target.value)} />
                  <button
                    className="sm primary"
                    onClick={async () => {
                      try {
                        await api.post('/api/v1/updates/inject', { bot_id: activeBotId, update: JSON.parse(injectUpdateDraft) });
                        showToast('Injected update');
                        await loadWorkspace(projectId);
                      } catch (err) {
                        showToast('Inject failed: ' + (err instanceof Error ? err.message : String(err)));
                      }
                    }}
                  >
                    Inject Update
                  </button>
                </div>
                <div className="section-head"><span>Queued & Delivered Updates ({updates.length})</span></div>
                {updates.map((u) => (
                  <div key={u.update_id} className="list-item">
                    <div className="list-item-row">
                      <span className="mono">#{u.update_id} {u.update_type}</span>
                      <span className={`badge ${u.acknowledged ? 'ok' : 'warn'}`}>{u.acknowledged ? 'ack' : 'pending'}</span>
                    </div>
                    <pre className="json-pre">{prettyJSON(u.payload_json)}</pre>
                  </div>
                ))}
              </>
            )}

            {rightTab === 'callbacks' && (
              <>
                <div className="section-head"><span>Callback Queries ({callbacks.length})</span></div>
                {callbacks.length === 0 && <div className="empty-state">No inline buttons clicked yet.</div>}
                {callbacks.map((cb) => (
                  <div key={cb.id} className="list-item">
                    <div className="list-item-row">
                      <span className="mono">{cb.data || '(empty)'}</span>
                      <span className={`badge ${cb.answered ? 'ok' : 'warn'}`}>{cb.answered ? 'answered' : 'pending'}</span>
                    </div>
                    {cb.answer_text && <div style={{ fontSize: 11.5, marginTop: 3 }}>Answer: {cb.answer_text}</div>}
                  </div>
                ))}
              </>
            )}

            {rightTab === 'status' && activeBot && (
              <>
                <div className="section-head"><span>Active Bot Configuration</span></div>
                <pre className="json-pre">{prettyJSON({
                  id: activeBot.id,
                  username: activeBot.username,
                  base_url: baseUrl,
                  api_url: `${baseUrl}/bot${activeBot.token}`,
                  privacy_mode: activeBot.privacy_mode,
                  webhook_url: activeBot.webhook_url || '(long polling)',
                  webhook_last_error: activeBot.webhook_last_error_message || null,
                  star_balance: activeBot.star_balance
                })}</pre>
              </>
            )}
          </div>
        </aside>
      </div>

      {/* Bottom Panel */}
      {showBottom && (
        <>
          <div className="resizer-h" onMouseDown={startDrag('y-bottom')} />
          <section className="panel-bottom" style={{ height: bottomHeight }} aria-label="Logs and timeline">
            <div className="tabs">
              {(['timeline', 'logs', 'tests', 'network'] as BottomTab[]).map((t) => (
                <button key={t} className={`tab ${bottomTab === t ? 'active' : ''}`} onClick={() => setBottomTab(t)}>
                  {t === 'timeline' ? `Event Timeline (${timeline.length})` : t === 'logs' ? `Execution Logs (${requests.length})` : t === 'tests' ? `Test Results (${testRuns.length})` : `Network Activity (${webhooks.length})`}
                </button>
              ))}
              {bottomTab === 'timeline' && (
                <input
                  style={{ marginLeft: 'auto', marginRight: 8, marginTop: 3, marginBottom: 3, width: 170 }}
                  placeholder="Filter event type..."
                  value={timelineFilter}
                  onChange={(e) => setTimelineFilter(e.target.value)}
                />
              )}
            </div>

            <div className="scroll-body" style={{ padding: 0 }}>
              {bottomTab === 'timeline' && (
                <table className="table-compact mono">
                  <thead>
                    <tr><th>Time</th><th>Event</th><th>Bot</th><th>Chat</th><th>Summary</th></tr>
                  </thead>
                  <tbody>
                    {timeline
                      .filter((ev) => !timelineFilter || ev.type.toLowerCase().includes(timelineFilter.toLowerCase()))
                      .map((ev, i) => (
                        <tr key={i}>
                          <td>{new Date(ev.timestamp).toLocaleTimeString()}</td>
                          <td><span className="badge accent">{ev.type}</span></td>
                          <td>{ev.bot_id || '-'}</td>
                          <td>{ev.chat_id || '-'}</td>
                          <td>{JSON.stringify(ev.data || {}).slice(0, 120)}</td>
                        </tr>
                      ))}
                  </tbody>
                </table>
              )}

              {bottomTab === 'logs' && (
                <table className="table-compact mono">
                  <thead>
                    <tr><th>ID</th><th>Method</th><th>Status</th><th>Latency</th><th>Fault</th><th>Error</th></tr>
                  </thead>
                  <tbody>
                    {requests.map((r) => (
                      <tr key={r.id} onClick={() => { setSelectedReq(r); setRightTab('inspector'); }} style={{ cursor: 'pointer' }}>
                        <td>#{r.id}</td>
                        <td>{r.api_method}</td>
                        <td><span className={`badge ${r.ok ? 'ok' : 'err'}`}>{r.status_code}</span></td>
                        <td>{r.duration_ms}ms</td>
                        <td>{r.fault_injected || '-'}</td>
                        <td style={{ color: 'var(--err)' }}>{r.error_message || '-'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}

              {bottomTab === 'tests' && (
                <table className="table-compact mono">
                  <thead>
                    <tr><th>Scenario</th><th>Status</th><th>Duration</th><th>Run Time</th></tr>
                  </thead>
                  <tbody>
                    {testRuns.map((tr) => (
                      <tr key={tr.id}>
                        <td>{tr.scenario_name}</td>
                        <td><span className={`badge ${tr.status === 'passed' ? 'ok' : 'err'}`}>{tr.status}</span></td>
                        <td>{tr.duration_ms}ms</td>
                        <td>{new Date(tr.created_at).toLocaleTimeString()}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}

              {bottomTab === 'network' && (
                <table className="table-compact mono">
                  <thead>
                    <tr><th>Update</th><th>Webhook URL</th><th>Attempt</th><th>Status</th><th>Latency</th><th>Error</th></tr>
                  </thead>
                  <tbody>
                    {webhooks.map((w) => (
                      <tr key={w.id}>
                        <td>#{w.update_id}</td>
                        <td>{w.url}</td>
                        <td>{w.attempt}</td>
                        <td><span className={`badge ${w.success ? 'ok' : 'err'}`}>{w.status_code || 'ERR'}</span></td>
                        <td>{w.duration_ms}ms</td>
                        <td style={{ color: 'var(--err)' }}>{w.error_message || '-'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </div>
          </section>
        </>
      )}

      {toast && <div className="toast" role="status">{toast}</div>}
    </div>
  );
};
