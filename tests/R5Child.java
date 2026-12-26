import java.net.*;
import java.nio.file.*;
import java.util.*;

// A test payload for the HMCL launch pipeline. It never reads Minecraft data.
public final class R5Child {
    public static void main(String[] argv) throws Exception {
        List<String> args=Arrays.asList(argv);
        int expected=args.indexOf("--expected");
        String target=args.get(expected+1), version=args.get(expected+2);
        String host=target.split(":")[0];
        int port=Integer.parseInt(target.split(":")[1]);
        if (!"127.0.0.1".equals(host)) throw new AssertionError("not loopback");
        if ("1.20.1".equals(version)) {
            if (args.indexOf("--quickPlayMultiplayer")<0 || !args.get(args.indexOf("--quickPlayMultiplayer")+1).equals(target)
                    || args.contains("--server")) throw new AssertionError("quick play");
        } else {
            if (!args.contains("--server") || !args.contains("--port") || args.contains("--quickPlayMultiplayer")
                    || !args.get(args.indexOf("--server")+1).equals(host)
                    || !args.get(args.indexOf("--port")+1).equals(""+port)) throw new AssertionError("legacy");
        }
        System.out.println("PASS HMCL arguments "+version);
        if (!Files.exists(Path.of("handoff"))) return;
        long deadline=System.nanoTime()+30_000_000_000L;
        while (!Files.exists(Path.of("proceed")) && System.nanoTime()<deadline) Thread.sleep(50);
        try (var tcp=new Socket(host,port);var udp=new DatagramSocket()) {
            tcp.setSoTimeout(4000);
            udp.setSoTimeout(4000);
            byte[] b=new byte[160];
            new Random().nextBytes(b);
            tcp.getOutputStream().write(b);
            if (!Arrays.equals(b,tcp.getInputStream().readNBytes(b.length))) throw new AssertionError();
            udp.connect(InetAddress.getByName(host),24454);
            udp.send(new DatagramPacket(b,b.length));
            var echo=new DatagramPacket(new byte[161],161);
            udp.receive(echo);
            if (!Arrays.equals(b,Arrays.copyOf(echo.getData(),echo.getLength()))) throw new AssertionError();
            Files.createFile(Path.of("received"));
        }
    }
}
