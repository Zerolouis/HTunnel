package htunnel;

import java.net.URI;
import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.security.KeyPair;
import java.security.KeyPairGenerator;
import java.util.*;
import org.apache.sshd.common.config.keys.FilePasswordProvider;
import org.apache.sshd.common.config.keys.writer.openssh.OpenSSHKeyEncryptionContext;
import org.apache.sshd.common.config.keys.writer.openssh.OpenSSHKeyPairResourceWriter;
import org.apache.sshd.common.keyprovider.FileKeyPairProvider;

record Profile(String host, int port, String fp, String preferred, String deviceId) {
    record Invite(Profile profile, String token) {
        @Override public String toString() { return "Invite[redacted]"; }
    }
    static final String ID = "[a-z0-9]([a-z0-9-]{0,46}[a-z0-9])?";
    static final String BLOCK = "[A-Za-z0-9_-]{43}";
    Profile {
        if (host == null || host.length() > 253 || !host.matches("[a-zA-Z0-9.-]+")
                || URI.create("ssh://" + host).getHost() == null
                || port < 1 || port > 65535 || fp == null || !fp.matches(BLOCK)
                || (preferred != null && !preferred.matches(ID))
                || (deviceId != null && !deviceId.matches("dev-[A-Za-z0-9_-]{22}"))) {
            throw new IllegalArgumentException("Invalid profile");
        }
    }

    static Invite parse(String text) {
        try {
            if (text.length() > 2048) throw new IllegalArgumentException();
            URI uri = URI.create(text);
            if (!"htunnel".equals(uri.getScheme()) || !"v1".equals(uri.getRawAuthority())
                    || !uri.getRawPath().isEmpty() || uri.getRawFragment() != null) throw new IllegalArgumentException();
            Map<String,String> fields = new HashMap<>();
            for (String pair : uri.getRawQuery().split("&", -1)) {
                String[] kv = pair.split("=", 2);
                if (kv.length != 2 || !Set.of("h","p","i","fp","s").contains(kv[0])
                        || fields.put(kv[0], URLDecoder.decode(kv[1], StandardCharsets.UTF_8)) != null)
                    throw new IllegalArgumentException();
            }
            if (!fields.get("i").matches(BLOCK) || !fields.get("p").matches("[0-9]{1,5}"))
                throw new IllegalArgumentException();
            return new Invite(new Profile(fields.get("h"), Integer.parseInt(fields.get("p")),
                fields.get("fp"), fields.get("s"), null), fields.get("i"));
        } catch (RuntimeException bad) {
            // URI parser exceptions may contain the complete invite.
            throw new IllegalArgumentException("Invalid invite");
        }
    }

    static KeyPair key(Path dir, String pass, boolean create) throws Exception {
        if (pass == null || pass.length() < 10) throw new IllegalArgumentException("Use at least 10 characters");
        Path path = dir.resolve("device.key");
        if (create && !Files.exists(path)) {
            var key = KeyPairGenerator.getInstance("Ed25519","BC").generateKeyPair();
            var context = new OpenSSHKeyEncryptionContext();
            context.setCipherType("256"); context.setPassword(pass);
            context.setKdfRounds(32);
            var tmp = Files.createTempFile(dir, ".key-", ".tmp");
            try {
                try (var out = Files.newOutputStream(tmp)) {
                    OpenSSHKeyPairResourceWriter.INSTANCE.writePrivateKey(key,"HTunnel",context,out);
                }
                Files.move(tmp,path);
            } finally { Files.deleteIfExists(tmp); }
        }
        var provider = new FileKeyPairProvider(path);
        provider.setPasswordFinder(FilePasswordProvider.of(pass));
        var keys = provider.loadKeys(null).iterator();
        if (!keys.hasNext()) throw new SecurityException("Unable to unlock device key");
        return keys.next();
    }
}
