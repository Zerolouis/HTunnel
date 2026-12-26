import java.nio.file.Path;
import java.lang.reflect.Field;
import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.util.concurrent.*;
import java.awt.image.BufferedImage;
import javax.imageio.ImageIO;
import javafx.application.Platform;
import javafx.scene.control.*;
import javafx.scene.image.PixelFormat;
import javafx.stage.*;
import javafx.scene.Scene;
import javafx.scene.layout.VBox;
import org.jackhuang.hmcl.setting.*;
import org.jackhuang.hmcl.ui.Controllers;
import org.jackhuang.hmcl.ui.decorator.Decorator;
import org.jackhuang.hmcl.ui.construct.AdvancedListItem;
import org.jackhuang.hmcl.ui.construct.LinePane;
import org.jackhuang.hmcl.ui.construct.Navigator;
import org.jackhuang.hmcl.util.i18n.I18n;
import org.jackhuang.hmcl.util.i18n.SupportedLocale;

class R4Process {
    public static void main(String[] args) throws Exception {
        long end = System.nanoTime() + TimeUnit.SECONDS.toNanos(90);
        while (!java.nio.file.Files.exists(Path.of(args[0])) && System.nanoTime() < end) Thread.sleep(100);
    }
}

public class WindowSmoke {
    static <T> T field(Object instance, String name, Class<T> type) throws Exception{
        Field f=instance.getClass().getDeclaredField(name);
        f.setAccessible(true);
        return type.cast(f.get(instance));
    }
    static <T>T fx(Callable<T> call)throws Exception{
        FutureTask<T> f=new FutureTask<>(call);
        Platform.runLater(f);
        return f.get(10,TimeUnit.SECONDS);
    }
    public static void main(String[] args) throws Exception {
        var in=new BufferedReader(new InputStreamReader(System.in));
        String link=in.readLine();
        var home=java.nio.file.Files.createTempDirectory(Path.of("."),"hmcl-ui-").toAbsolutePath();
        System.setProperty("hmcl.home",home.resolve("user").toString());
        System.setProperty("hmcl.dir",home.resolve("local").toString());
        SettingsManager.init();
        I18n.setLocale(SupportedLocale.getLocaleByName("zh-Hans"));
        Platform.startup(()->Platform.setImplicitExit(false));
        try {
            var navigation=fx(()->{
                Accounts.init();
                GameDirectoryManager.init();
                var root = Controllers.getRootPage();
                var decorator = new Decorator(root, ignored -> {});
                Field f = Controllers.class.getDeclaredField("decorator");
                f.setAccessible(true);
                f.set(null, decorator);
                var scene = new Scene(decorator.getRoot(), 816, 506);
                StyleSheets.init(scene);
                var stage = new Stage(StageStyle.UNDECORATED);
                stage.setX(-8000);
                stage.setY(-8000);
                stage.setScene(scene);
                stage.show();
                var nav = field(decorator,"navigator",Navigator.class);
                return nav;
            });
            Thread.sleep(500);
            var item=fx(()->{
                capture(navigation.getScene(),Path.of(args[0]).resolveSibling("hmcl-home.png"));
                var sidebar = (VBox)Controllers.getRootPage().getSidebar().getContent();
                var items = sidebar.getChildren().stream().filter(AdvancedListItem.class::isInstance)
                        .map(AdvancedListItem.class::cast).toList();
                for(int i=1;i<items.size();i++){
                    if(I18n.i18n("htunnel").equals(items.get(i).getTitle())){
                        if(!I18n.i18n("terracotta").equals(items.get(i-1).getTitle()))throw new AssertionError("wrong position");
                        items.get(i).fire();
                        return items.get(i);
                    }
                }
                throw new AssertionError("Missing tunnel entry");
            });
            Thread.sleep(450);
            Object window=fx(()->{
                var w = navigation.getCurrentPage();
                if(!w.getClass().getSimpleName().equals("TunnelPage"))throw new AssertionError("Wrong page");
                capture(navigation.getScene(),Path.of(args[0]).resolveSibling("tunnel-config.png"));
                field(w,"profile",ComboBox.class).getEditor().setText("test");
                field(w,"invite",PasswordField.class).setText(link);
                field(w,"connect",Button.class).fire();
                return w;
            });
            long deadline=System.nanoTime()+TimeUnit.SECONDS.toNanos(20);
            while(true){
                Thread.sleep(200);
                if(fx(()-> {
                    var method=window.getClass().getDeclaredMethod("update");
                    method.setAccessible(true);
                    method.invoke(window);
                    if(field(window,"games",ComboBox.class).getValue()==null)return false;
                    if(!field(window,"invite",PasswordField.class).getText().isEmpty())throw new AssertionError();
                    return true;
                }))break;
                if(System.nanoTime()>deadline)throw new AssertionError(fx(()->field(window,"status",LinePane.class).getSubtitle()));
            }
            Thread.sleep(600);
            if (args.length > 1 && args[1].equals("--handoff")) {
                Object tunnel = fx(() -> field(window, "active", Object.class));
                var endpoints = (java.util.List<?>)tunnel.getClass().getMethod("endpoints").invoke(tunnel);
                var type = Class.forName("htunnel.Tunnel$Endpoint");
                Object game = null;
                for (Object ep : endpoints)
                    if ("minecraft".equals(type.getMethod("kind").invoke(ep))) game = ep;
                if (game == null) throw new AssertionError("missing game");
                if (!(boolean)tunnel.getClass().getMethod("isCurrent", type).invoke(tunnel, game))
                    throw new AssertionError("preflight failed");
                if (!((java.util.List<?>)tunnel.getClass().getMethod("profiles").invoke(null)).contains("test"))
                    throw new AssertionError("profile missing");
                for (int i = 0; i < 2; i++) {
                    Process proc = new ProcessBuilder(Path.of(System.getProperty("java.home"), "bin", "java.exe").toString(),
                            "-cp", System.getProperty("java.class.path"), "R4Process", "exit-" + i)
                            .redirectOutput(ProcessBuilder.Redirect.DISCARD).redirectError(ProcessBuilder.Redirect.DISCARD).start();
                    if (!(boolean)tunnel.getClass().getMethod("attach", Process.class, type).invoke(tunnel, proc, game)) {
                        proc.destroy();
                        throw new AssertionError("handoff failed");
                    }
                }
            }
            Object lease=fx(()->{
                var method=window.getClass().getDeclaredMethod("update");
                method.setAccessible(true);
                method.invoke(window);
                Object active=field(window,"active",Object.class);
                if(active==null || field(window,"inviteRow",LinePane.class).isVisible())throw new AssertionError("inactive mapping");
                navigation.close();
                return active;
            });
            Thread.sleep(500);
            fx(()->{
                item.fire();
                if(navigation.getCurrentPage()!=window)throw new AssertionError("new page on return");
                if(field(window,"active",Object.class)!=lease)throw new AssertionError("lease lost on return");
                return null;
            });
            Thread.sleep(500);
            fx(()->{
                capture(navigation.getScene(), Path.of(args[0]));
                if(!Window.getWindows().contains(navigation.getScene().getWindow()) || Window.getWindows().size()!=1)
                    throw new AssertionError("Unexpected window");
                if(!field(window,"launch",Button.class).isDisabled())throw new AssertionError("No game instance selected");
                field(window,"disconnect",Button.class).fire();
                navigation.close();
                return null;
            });
            Thread.sleep(500);
            System.out.println("PASS embedded HMCL settings page, navigation, registration, local mappings, no-instance guard and disconnect");
        }finally{Platform.exit();}
        System.exit(0);
    }
    static void capture(Scene scene, Path file) throws Exception {
        var image=scene.snapshot(null);
        int width=(int)image.getWidth(),height=(int)image.getHeight();
        var out=new BufferedImage(width,height,BufferedImage.TYPE_INT_ARGB);
        int[] pixels=new int[width*height];
        image.getPixelReader().getPixels(0,0,width,height,PixelFormat.getIntArgbInstance(),pixels,0,width);
        out.setRGB(0,0,width,height,pixels,0,width);
        ImageIO.write(out,"png",file.toFile());
    }
}
