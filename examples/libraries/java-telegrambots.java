// Java (TelegramBots v7+) connection example for Nero Sandbox
import org.telegram.telegrambots.client.okhttp.OkHttpTelegramClient;
import org.telegram.telegrambots.meta.TelegramUrl;
import org.telegram.telegrambots.meta.api.methods.GetMe;

public class NeroBotExample {
    public static void main(String[] args) throws Exception {
        String token = System.getenv("NERO_BOT_TOKEN");
        // Point TelegramUrl directly to local Nero Sandbox
        TelegramUrl neroUrl = new TelegramUrl("http", "127.0.0.1", 8787, false);
        OkHttpTelegramClient client = new OkHttpTelegramClient(token, neroUrl);

        var me = client.execute(new GetMe());
        System.out.println("Connected to Nero Sandbox as @" + me.getUserName());
    }
}
