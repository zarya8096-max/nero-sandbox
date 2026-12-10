// Rust (frankenstein) connection example for Nero Sandbox
// Cargo.toml:
//   frankenstein = { version = "0.37", features = ["async-http-client"] }
//   tokio = { version = "1", features = ["full"] }

use frankenstein::client_reqwest::Bot;
use frankenstein::methods::SendMessageParams;
use frankenstein::AsyncTelegramApi;
use std::env;

#[tokio::main]
async fn main() {
    let base = env::var("NERO_BASE_URL").unwrap_or_else(|_| "http://127.0.0.1:8787".into());
    let token = env::var("NERO_BOT_TOKEN").expect("set NERO_BOT_TOKEN");

    // frankenstein takes the full "/bot<TOKEN>" endpoint URL
    let endpoint = format!("{}/bot{}", base.trim_end_matches('/'), token);
    let bot = Bot::new_url(&endpoint);

    let me = bot.get_me().await.expect("getMe failed");
    println!("Connected via frankenstein as: {:?}", me.result.username);

    if let Ok(chat_id_str) = env::var("NERO_TEST_CHAT_ID") {
        let chat_id: i64 = chat_id_str.parse().expect("numeric chat id");
        let params = SendMessageParams::builder()
            .chat_id(chat_id)
            .text("Hello from Rust frankenstein + Nero Sandbox!")
            .build();
        bot.send_message(&params).await.expect("sendMessage failed");
    }
}
