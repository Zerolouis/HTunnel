import htunnel.Tunnel;
import org.jackhuang.hmcl.auth.AuthInfo;
import org.jackhuang.hmcl.game.*;
import org.jackhuang.hmcl.java.JavaRuntime;
import org.jackhuang.hmcl.launch.DefaultLauncher;
import org.jackhuang.hmcl.util.versioning.GameVersionNumber;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.lang.reflect.Proxy;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import java.util.Set;
import java.util.UUID;
import java.util.concurrent.TimeUnit;

// Exercises HMCL's actual process builder with an isolated synthetic game, no account or game files.
public final class R5Launch {
    static Process launch(Path tmp, String version, String target) throws Exception {
        var id = new GameInstanceID("r5-test");
        var layout = new DefaultGameRepositoryLayout(tmp);
        var manifest = new GameInstanceManifest(id).withMainClass("R5Child")
                .withArguments(new Arguments().addJVMArguments("-cp", "$"+"{classpath}"));
        var instance = (GameInstance) Proxy.newProxyInstance(R5Launch.class.getClassLoader(),
                new Class<?>[]{GameInstance.class}, (self, method, args) -> switch (method.getName()) {
                    case "getId" -> id;
                    case "getLayout" -> layout;
                    case "getVersion" -> GameVersionNumber.asGameVersion(version);
                    case "getManifest", "getResolvedManifest" -> manifest;
                    case "getInstanceJarFile" -> tmp.resolve("probe.jar");
                    case "getActualAssetDirectory", "getInstanceRoot", "getRunDirectory", "getNativeDirectory" -> tmp;
                    case "getModLoaders" -> Set.of();
                    case "hasComponent" -> false;
                    default -> throw new UnsupportedOperationException(method.getName());
                });
        var options = new LaunchOptions.Builder().setGameDir(tmp).setInstanceId(id)
                .setJava(JavaRuntime.CURRENT_JAVA).setJavaExecutable(Path.of(System.getProperty("java.home"), "bin", "java.exe"))
                .setWidth(800).setHeight(480).setMaxMemory(64).setNoGeneratedJVMArgs(true)
                .setUseCustomNatives(true).setGameArguments(List.of("--expected",target,version))
                .setQuickPlayOption(new QuickPlayOption.MultiPlayer(target)).create();
        try (var info = new AuthInfo("HTunnelTest", UUID.randomUUID(), "dummy", "legacy", "{}")) {
            return new DefaultLauncher(instance,manifest,info,options,null,false).launch().getProcess();
        }
    }

    public static void main(String[] args) throws Exception {
        Path tmp=Path.of("").toAbsolutePath();
        if (!Files.isRegularFile(tmp.resolve("probe.jar"))) throw new IllegalArgumentException("requires isolated fixture");
        if (args.length == 1 && args[0].equals("--reject-old")) {
            try (var ignored=Tunnel.open("test","")) {
                throw new AssertionError("mismatched daemon accepted");
            } catch (java.io.IOException e) {
                if (!"UNTRUSTED_DAEMON".equals(e.getMessage())) throw e;
                System.out.println("PASS HMCL rejected mismatched daemon before unlock");
                return;
            }
        }
        for (String version : List.of("1.19.4","1.20.1")) {
            Process p=launch(tmp,version,"127.0.0.1:51023");
            if (!p.waitFor(10,TimeUnit.SECONDS) || p.exitValue()!=0) {
                p.destroy();
                throw new AssertionError("command line " + version);
            }
        }
        if (args.length == 0) return;
        var in=new BufferedReader(new InputStreamReader(System.in));
        try (Tunnel tunnel=Tunnel.open("test",in.readLine())) {
            var game=tunnel.endpoints().stream().filter(e->e.id().equals("mc-main")).findFirst().orElseThrow();
            if (!tunnel.isCurrent(game)) throw new AssertionError("mapping invalid");
            var changed=new Tunnel.Endpoint(game.id(),game.protocol(),game.kind(),game.lane(),game.port()+1,game.state());
            if (tunnel.isCurrent(changed)) throw new AssertionError("stale mapping accepted");
            Files.createFile(tmp.resolve("handoff"));
            var p=launch(tmp,"1.20.1",game.address());
            if (!tunnel.attach(p,game)) {
                p.destroy();
                throw new AssertionError("process handoff");
            }
            System.out.println("ATTACHED " + p.pid());
        }
    }
}
