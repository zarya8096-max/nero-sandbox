import { describe, expect, it, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { App } from './App';

beforeEach(() => {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      const mockMap: Record<string, unknown> = {
        '/api/v1/projects': { projects: [{ id: 'default', name: 'Default Workspace', description: '' }] },
        '/api/v1/bots': { bots: [{ id: 900000001, username: 'demo_bot', token: '900000001:TEST', privacy_mode: true, star_balance: 0 }], base_url: 'http://127.0.0.1:8787' },
        '/api/v1/users': { users: [{ id: 100001, first_name: 'Alice', username: 'alice_dev', star_balance: 1000 }] },
        '/api/v1/chats': { chats: [{ id: 100001, type: 'private', title: 'Alice' }] },
        '/api/v1/messages': { messages: [] },
        '/api/v1/inspector/requests': { requests: [] },
        '/api/v1/updates': { updates: [] },
        '/api/v1/callbacks': { callbacks: [] },
        '/api/v1/invoices': { invoices: [] },
        '/api/v1/faults': { rules: [], seed: 42 },
        '/api/v1/webhooks/deliveries': { deliveries: [] },
        '/api/v1/scenarios': { scenarios: [] },
        '/api/v1/test-runs': { runs: [] },
        '/api/v1/snapshots': { snapshots: [] },
        '/api/v1/fidelity': { fidelity: { parse_mode_strict: true, enforce_limits: true } }
      };
      const key = Object.keys(mockMap).find((k) => url.startsWith(k));
      const payload = key ? mockMap[key] : { members: [] };
      return {
        ok: true,
        status: 200,
        text: async () => JSON.stringify(payload)
      };
    })
  );
});

describe('Nero Sandbox App', () => {
  it('renders brand header and workspace controls', async () => {
    render(<App />);
    expect(screen.getByText('Nero Sandbox')).toBeTruthy();
    await waitFor(() => {
      expect(screen.getByLabelText('Message input')).toBeTruthy();
    });
  });
});
