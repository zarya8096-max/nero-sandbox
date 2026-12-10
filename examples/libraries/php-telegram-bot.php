<?php
/**
 * Connect PHP (irazasyed/telegram-bot-sdk or raw Guzzle/cURL) to local Nero Sandbox.
 */

$baseUrl = rtrim(getenv('NERO_BASE_URL') ?: 'http://127.0.0.1:8787', '/');
$token = getenv('NERO_BOT_TOKEN');
if (!$token) {
    fwrite(STDERR, "Set NERO_BOT_TOKEN\n");
    exit(1);
}

// Example using telegram-bot-sdk (composer require irazasyed/telegram-bot-sdk):
//   $telegram = new Telegram\Bot\Api($token, false, null, $baseUrl . '/bot');
//   $me = $telegram->getMe();

// Zero-dependency PHP cURL example:
function tgCall(string $baseUrl, string $token, string $method, array $params = []): array {
    $ch = curl_init("{$baseUrl}/bot{$token}/{$method}");
    curl_setopt_array($ch, [
        CURLOPT_POST => true,
        CURLOPT_RETURNTRANSFER => true,
        CURLOPT_HTTPHEADER => ['Content-Type: application/json'],
        CURLOPT_POSTFIELDS => json_encode($params),
    ]);
    $raw = curl_exec($ch);
    curl_close($ch);
    return json_decode($raw ?: '{}', true) ?: [];
}

$me = tgCall($baseUrl, $token, 'getMe');
echo "Connected bot: " . json_encode($me) . PHP_EOL;
