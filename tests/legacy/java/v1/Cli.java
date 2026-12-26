package htunnel;

import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.security.Security;
import java.util.Arrays;
import org.bouncycastle.jce.provider.BouncyCastleProvider;

public final class Cli {
    private static final BufferedReader INPUT = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8));
    private static String secret(String title) throws IOException {
        if (System.console() == null) return INPUT.readLine();
        char[] line = System.console().readPassword("%s: ",title);
        if (line == null) throw new EOFException();
        try { return new String(line); } finally { Arrays.fill(line,'\0'); }
    }
    public static void main(String[] args) {
        try {
            if (args.length!=2 || !java.util.Set.of("import","list","start").contains(args[0])) {
                System.err.println("Usage: java -jar htunnel.jar import|list|start PROFILE_DIR");
                System.exit(2);
            }
            Security.addProvider(new BouncyCastleProvider());
            Path dir=Path.of(args[1]).toAbsolutePath();
            Path file=dir.resolve("profile.json");
            if ("import".equals(args[0])) {
                var info=Tunnel.register(dir,secret("Invite"),secret("Device passphrase (10+ characters)"));
                System.out.println("REGISTERED "+info.id());
                return;
            }
            var pass=secret("Device passphrase");
            if ("list".equals(args[0])) {
                var p=Transport.JSON.fromJson(Files.readString(file),Profile.class);
                if (p.deviceId()==null) throw new IllegalArgumentException("Missing device");
                var key=Profile.key(dir,pass,false);
                try(var t=new Transport(p,key,null)){
                    System.out.println(Transport.JSON.toJson(t.manifest("game")));
                    t.ping();
                }
                return;
            }
            try(var manager=Tunnel.open(dir,pass)){
                Runtime.getRuntime().addShutdownHook(new Thread(manager::close));
                manager.awaitStop();
            }
        } catch (Exception e) {
            System.err.println("FAILED "+e.getClass().getSimpleName());
            if (e instanceof SecurityException) System.err.println(e.getMessage());
            System.exit(1);
        }
    }
}
