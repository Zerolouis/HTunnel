package htunnel;

import com.google.gson.*;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.security.KeyPair;
import java.time.Duration;
import java.util.*;
import java.util.concurrent.atomic.AtomicBoolean;
import org.apache.sshd.client.SshClient;
import org.apache.sshd.client.auth.password.UserAuthPasswordFactory;
import org.apache.sshd.client.auth.pubkey.UserAuthPublicKeyFactory;
import org.apache.sshd.client.config.hosts.HostConfigEntryResolver;
import org.apache.sshd.client.session.ClientSession;
import org.apache.sshd.common.SshConstants;
import org.apache.sshd.common.config.keys.KeyUtils;
import org.apache.sshd.common.config.keys.PublicKeyEntry;
import org.apache.sshd.common.digest.BuiltinDigests;
import org.apache.sshd.common.keyprovider.KeyIdentityProvider;

final class Transport implements AutoCloseable {
    static final Gson JSON = new GsonBuilder().setStrictness(Strictness.STRICT).create();
    static final String NS = "@htunnel.example";
    static final Duration WAIT = Duration.ofSeconds(10);
    record Service(String id, String kind, String protocol, String lane, int defaultLocalPort, String portPolicy) {}
    record Manifest(int schemaVersion, String revision, List<Service> services) {
        Manifest {
            if (schemaVersion != 1 || revision == null || services == null || services.size()>64)
                throw new IllegalArgumentException("Unsupported manifest");
            var ids = new HashSet<String>();
            for (Service s: services) {
                if (!s.id().matches(Profile.ID) || !ids.add(s.id()) || s.kind()==null
                        || !Set.of("tcp","udp").contains(s.protocol())
                        || !Set.of("game","voice","bulk").contains(s.lane())
                        || !Set.of("preferred","fixed","dynamic").contains(s.portPolicy())
                        || s.defaultLocalPort()<1 || s.defaultLocalPort()>65535)
                    throw new IllegalArgumentException("Invalid service");
            }
            services = List.copyOf(services);
        }
    }
    final SshClient client;
    final ClientSession session;
    final AtomicBoolean badHost = new AtomicBoolean();

    Transport(Profile profile, KeyPair key, String token) throws Exception {
        client = SshClient.setUpDefaultClient();
        client.setHostConfigEntryResolver(HostConfigEntryResolver.EMPTY);
        client.setKeyIdentityProvider(KeyIdentityProvider.EMPTY_KEYS_PROVIDER);
        client.setServerKeyVerifier((s, addr, offered) -> {
            String expected = "SHA256:" + profile.fp().replace('-', '+').replace('_', '/');
            boolean ok = expected.equals(KeyUtils.getFingerPrint(BuiltinDigests.sha256, offered));
            if (!ok) badHost.set(true);
            return ok;
        });
        if (token != null) client.setUserAuthFactories(List.of(UserAuthPasswordFactory.INSTANCE));
        else client.setUserAuthFactories(List.of(UserAuthPublicKeyFactory.INSTANCE));
        try {
            client.start();
            session = client.connect(token != null ? "enroll" : profile.deviceId(),profile.host(),profile.port())
                    .verify(WAIT).getSession();
            if (token == null) session.addPublicKeyIdentity(key);
            else session.addPasswordIdentity(token);
            var auth = session.auth();
            try { auth.verify(WAIT); }
            catch (IOException e) {
                if (session.isOpen() && auth.isDone()) throw new SecurityException("Authentication failed");
                throw e;
            }
        } catch (Exception e) {
            client.stop();
            if (badHost.get()) throw new SecurityException("Server identity mismatch");
            throw e;
        }
    }

    static Profile register(Profile.Invite invite, KeyPair key) throws Exception {
        var p = invite.profile();
        try (var t = new Transport(p, key, invite.token())) {
            var data = t.request("register", Map.of("v",1,"publicKey",PublicKeyEntry.toString(key.getPublic()),"label","CLI"));
            return new Profile(p.host(),p.port(),p.fp(),p.preferred(),data.get("deviceId").getAsString());
        }
    }

    private synchronized JsonObject request(String op, Object body) throws Exception {
        String name = op+NS;
        var packet = session.createBuffer(SshConstants.SSH_MSG_GLOBAL_REQUEST);
        packet.putString(name);
        packet.putBoolean(true);
        packet.putString(JSON.toJson(body));
        var result = session.request(name,packet,WAIT);
        int limit = op.equals("manifest") ? 24576 : 4096;
        if (result == null || result.available() > limit+4 || result.available()<4)
            throw new IOException("Request rejected: "+op);
        byte[] payload = result.getBytes();
        if (result.available()!=0) throw new IOException("Trailing data");
        String text=StandardCharsets.UTF_8.newDecoder().decode(ByteBuffer.wrap(payload)).toString();
        return JSON.fromJson(text,JsonObject.class);
    }

    Manifest manifest(String lane) throws Exception {
        return JSON.fromJson(request("manifest", Map.of("v",1,"lane",lane)),Manifest.class);
    }
    String ping() throws Exception {
        String nonce = UUID.randomUUID().toString();
        var result=request("ping",Map.of("v",1,"nonce",nonce));
        if (!nonce.equals(result.get("nonce").getAsString())) throw new IOException("Invalid ping reply");
        return result.get("revision").getAsString();
    }
    public void close() {
        try {
            if (!session.close(false).await(Duration.ofSeconds(2))) session.close(true);
        } catch (IOException e) { session.close(true); }
        finally { client.stop(); }
    }
}
