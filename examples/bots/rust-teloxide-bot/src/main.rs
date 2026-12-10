use std::env;
use teloxide::dispatching::UpdateFilterExt;
use teloxide::dptree;
use teloxide::prelude::*;
use teloxide::types::{InlineKeyboardButton, InlineKeyboardMarkup, LabeledPrice};
use url::Url;

/// Example Rust Telegram Bot (teloxide) targeting Nero Sandbox locally.
///
/// Run:
///   NERO_BASE_URL=http://127.0.0.1:8787 \
///   NERO_BOT_TOKEN=<LOCAL_TOKEN> \
///   cargo run
#[tokio::main]
async fn main() {
    let base_url = env::var("NERO_BASE_URL").unwrap_or_else(|_| "http://127.0.0.1:8787".to_string());
    let token = env::var("NERO_BOT_TOKEN").expect("NERO_BOT_TOKEN must be set (get it from `nero bot list`)");

    let api_url = Url::parse(&base_url).expect("NERO_BASE_URL must be a valid URL");
    let bot = Bot::new(&token).set_api_url(api_url);

    let me = bot.get_me().await.expect("Failed to connect to Nero Sandbox getMe");
    println!(
        "Rust teloxide bot connected to Nero Sandbox ({base_url}) as @{}",
        me.username()
    );

    let base_for_rich = base_url.clone();
    let token_for_rich = token.clone();

    let handler = dptree::entry()
        .branch(Update::filter_message().endpoint(move |bot: Bot, msg: Message| {
            let base = base_for_rich.clone();
            let tok = token_for_rich.clone();
            async move { handle_message(bot, msg, &base, &tok).await }
        }))
        .branch(Update::filter_callback_query().endpoint(handle_callback))
        .branch(Update::filter_pre_checkout_query().endpoint(handle_pre_checkout));

    Dispatcher::builder(bot, handler)
        .enable_ctrlc_handler()
        .build()
        .dispatch()
        .await;
}

async fn handle_message(bot: Bot, msg: Message, base_url: &str, token: &str) -> ResponseResult<()> {
    // Handle virtual Telegram Stars successful payment
    if let Some(payment) = msg.successful_payment() {
        bot.send_message(
            msg.chat.id,
            format!(
                "Payment confirmed! Received {} {} (charge: {})",
                payment.total_amount, payment.currency, payment.telegram_payment_charge_id
            ),
        )
        .await?;
        return Ok(());
    }

    let Some(text) = msg.text() else {
        return Ok(());
    };

    match text.trim() {
        "/start" => {
            let keyboard = InlineKeyboardMarkup::new(vec![
                vec![
                    InlineKeyboardButton::callback("Buy Pro (25 ★)", "buy_pro"),
                    InlineKeyboardButton::callback("Send Rich Doc", "send_rich"),
                ],
                vec![InlineKeyboardButton::callback("Ping", "ping")],
            ]);
            bot.send_message(
                msg.chat.id,
                "Welcome to Nero Rust Bot (teloxide)!\nCommands: /buy, /rich, or click a button below.",
            )
            .reply_markup(keyboard)
            .await?;
        }
        "/buy" => {
            send_stars_invoice(&bot, msg.chat.id).await?;
        }
        "/rich" => {
            // Demonstrates Bot API 10.4 sendRichMessage directly against Nero Sandbox
            let client = reqwest::Client::new();
            let url = format!("{}/bot{}/sendRichMessage", base_url.trim_end_matches('/'), token);
            let _ = client
                .post(url)
                .json(&serde_json::json!({
                    "chat_id": msg.chat.id.0,
                    "rich_message": {
                        "markdown": "# Rust Bot Status\n\n| Runtime | Framework |\n| --- | --- |\n| Rust | teloxide |\n\n- [x] Connected to Nero Sandbox\n- [x] Bot API 10.5 Rich Messages active"
                    }
                }))
                .send()
                .await;
        }
        other => {
            bot.send_message(msg.chat.id, format!("Rust echo: {other}")).await?;
        }
    }
    Ok(())
}

async fn handle_callback(bot: Bot, q: CallbackQuery) -> ResponseResult<()> {
    bot.answer_callback_query(q.id.clone()).text("Handled by Rust!").await?;
    let Some(data) = q.data.as_deref() else {
        return Ok(());
    };
    let Some(chat_id) = q.message.as_ref().map(|m| m.chat().id) else {
        return Ok(());
    };
    match data {
        "ping" => {
            bot.send_message(chat_id, "Pong from Rust teloxide!").await?;
        }
        "buy_pro" => {
            send_stars_invoice(&bot, chat_id).await?;
        }
        _ => {}
    }
    Ok(())
}

async fn handle_pre_checkout(bot: Bot, q: PreCheckoutQuery) -> ResponseResult<()> {
    bot.answer_pre_checkout_query(q.id, true).await?;
    Ok(())
}

async fn send_stars_invoice(bot: &Bot, chat_id: ChatId) -> ResponseResult<()> {
    bot.send_invoice(
        chat_id,
        "Rust Pro Plan",
        "Simulated Telegram Stars purchase via teloxide",
        "rust_pro_25",
        "XTR",
        vec![LabeledPrice::new("Pro Plan", 25)],
    )
    .await?;
    Ok(())
}
