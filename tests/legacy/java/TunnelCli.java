import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.Map;
import org.apache.sshd.client.SshClient;
import org.apache.sshd.client.config.hosts.HostConfigEntryResolver;
import org.apache.sshd.common.config.keys.KeyUtils;
import org.apache.sshd.common.config.keys.PublicKeyEntry;
import org.apache.sshd.common.keyprovider.FileKeyPairProvider;
import org.apache.sshd.common.util.net.SshdSocketAddress;

/** Phase 1 CLI. Only the loopback iperf service is forwarded. */
public final class TunnelCli {
    public static void main(String[] args) throws Exception {
        if (args.length != 6) {
            throw new IllegalArgumentException("host port user clientPrivateKey hostPublicKey localPort");
        }
        var expected = PublicKeyEntry.parsePublicKeyEntry(Files.readString(Path.of(args[4])).trim())
            .resolvePublicKey(null, Map.of(), null);
        if (expected == null) throw new IllegalArgumentException("missing server key");
        try (var client = SshClient.setUpDefaultClient()) {
            client.setHostConfigEntryResolver(HostConfigEntryResolver.EMPTY);
            client.setKeyIdentityProvider(new FileKeyPairProvider(Path.of(args[3])));
            client.setServerKeyVerifier((session, address, key) -> KeyUtils.compareKeys(expected, key));
            client.start();
            try (var session = client.connect(args[2], args[0], Integer.parseInt(args[1]))
                    .verify(Duration.ofSeconds(10)).getSession()) {
                session.auth().verify(Duration.ofSeconds(10));
                var bound = session.startLocalPortForwarding(
                    new SshdSocketAddress("127.0.0.1", Integer.parseInt(args[5])),
                    new SshdSocketAddress("127.0.0.1", 45201));
                System.out.println("READY " + bound);
                session.waitFor(java.util.Set.of(org.apache.sshd.client.session.ClientSession.ClientSessionEvent.CLOSED), 0L);
            }
        }
    }
}
