# Automated Test Scenarios & Assertions Reference

Nero Sandbox runs declarative **YAML** or **JSON** test scenarios headlessly via CLI (`nero test run ./tests`), via Web UI, or via MCP (`scenario_run`).

## Scenario Schema

```yaml
name: Bot onboarding and subscription    # required
description: Optional summary            # optional
seed: 42                                 # optional deterministic PRNG seed for faults
reset_before: true                       # optional reset messages/logs/payments before run
steps:
  - action: create_user
    alias: customer
    username: test_customer
    first_name: Test Customer
    star_balance: 500

  - action: send_message
    user: customer
    text: /start

  - assert:
      type: message_contains
      text: Welcome
      from_bot_only: true
      timeout_ms: 5000
```

## Supported Actions

| Action | Key Fields | Description |
|--------|------------|-------------|
| `create_user` | `alias`, `username`, `first_name`, `last_name`, `is_premium`, `star_balance` | Creates a virtual persona & private chat |
| `create_bot` | `alias`, `username`, `first_name` | Creates a simulated bot |
| `create_chat` | `alias`, `chat_type` (`group`/`supergroup`/`channel`), `title`, `username` | Creates a simulated chat |
| `add_member` | `chat`, `user` or `bot`, `role` (`creator`/`administrator`/`member`/`restricted`) | Adds member with permissions |
| `send_message` | `user`, `chat` (optional), `bot` (optional), `text` | Sends a user message & queues Telegram Update |
| `click_button` | `user`, `chat`, `bot`, `text` or `callback_data` | Clicks latest matching inline keyboard button |
| `simulate_payment` | `user`, `bot`, `status` (`success`/`failed`/`cancelled`/`delay`/`duplicate`), `delay_ms`, `skip_pre_checkout` | Simulates virtual invoice payment |
| `enable_fault` | `fault_type`, `bot`, `method`, `max_count`, `delay_ms` | Activates a fault injection rule |
| `clear_faults` | — | Clears all active faults |
| `snapshot_create` | `snapshot_name` | Saves point-in-time project state |
| `snapshot_restore` | `snapshot_name` | Restores a saved snapshot |
| `reset_state` | — | Clears transient messages, updates, payments, logs |
| `sleep` | `delay_ms` | Waits for specified milliseconds |

## Supported Assertions

Every assertion supports `timeout_ms` (default `3000`) and polls until satisfied or timed out:

1. `message_exists` — Checks an active message exists (`chat_id`, `bot_id`, `from_bot_only`)
2. `message_contains` — Substring match on `text` or `caption`
3. `message_regex` — Regular expression `pattern` match
4. `button_exists` — Inline or reply button matching `button_text` or `callback_data`
5. `button_contains` — Substring match on button label
6. `file_sent` — Verifies a file/media message (`media_type` optional)
7. `message_deleted` — Verifies a message was marked deleted
8. `message_edited` — Verifies a message was edited (optional `text` substring)
9. `invoice_exists` — Verifies a virtual invoice exists (`currency`, `text`)
10. `payment_status` — Verifies an invoice reached `status` (`pending`/`paid`/`failed`/`cancelled`/`refunded`)
11. `api_request_count` — Verifies recorded Bot API call count (`method`, `min_count`, `max_count`)
12. `no_errors` — Asserts zero failed Bot API calls
13. `response_time_ms` — Asserts all matching API calls completed within `max_ms`
14. `event_order` — Asserts API methods occurred in `expected_order` subsequence
15. `user_state` — Checks `expected_stars` and `expected_banned` for `user_id`
16. `chat_state` — Checks `expected_title` and `expected_pinned` for `chat_id`

## Output Formats & Exit Codes

- `--format text` (default): Human-readable step report
- `--format json`: Machine-readable `SuiteReport` JSON
- `--format junit`: Standard JUnit XML for GitHub Actions / GitLab CI / Jenkins
- Exit code `0` when all scenarios pass, `1` when any scenario fails, `2` on invalid CLI arguments.
