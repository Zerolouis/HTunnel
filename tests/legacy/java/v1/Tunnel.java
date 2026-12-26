package htunnel;

import java.io.*;
import java.net.*;
import java.nio.file.*;
import java.security.*;
import java.util.*;
import org.bouncycastle.jce.provider.BouncyCastleProvider;

/** Application API. Registration, opening and closing must run outside the UI thread. */
public final class Tunnel implements AutoCloseable {
    public record Endpoint(String id, String kind, String protocol, String lane, int port, boolean connected) {
        public String address(){return "127.0.0.1:"+port;}
    }
    private final Manager manager;
    private Tunnel(Manager manager){this.manager=manager;}
    private static synchronized void provider(){
        if(Security.getProvider("BC")==null)Security.addProvider(new BouncyCastleProvider());
    }

    public static ProfileInfo register(Path dir,String link,String password)throws Exception {
        provider();
        Path file=dir.resolve("profile.json");
        if(Files.exists(file))throw new FileAlreadyExistsException("Already registered");
        var invite=Profile.parse(link);
        Files.createDirectories(dir);
        var key=Profile.key(dir,password,true);
        var p=Transport.register(invite,key);
        Path tmp=Files.createTempFile(dir,".profile-",".tmp");
        try{
            Files.writeString(tmp,Transport.JSON.toJson(p));
            Files.move(tmp,file);
        }finally{Files.deleteIfExists(tmp);}
        return new ProfileInfo(p.deviceId(),p.host());
    }

    public record ProfileInfo(String id,String host) {}

    public static Tunnel open(Path dir,String password) throws Exception{
        provider();
        var profile=Transport.JSON.fromJson(Files.readString(dir.resolve("profile.json")),Profile.class);
        if(profile.deviceId()==null)throw new IOException("Missing device");
        Manager manager=new Manager(profile,Profile.key(dir,password,false));
        try{
            manager.start();
            return new Tunnel(manager);
        }catch(Exception|Error e){
            manager.close();
            throw e;
        }
    }

    public List<Endpoint> endpoints(){
        var result=new ArrayList<Endpoint>();
        for(var s:manager.policy){
            var socket=manager.bindings.get(s);
            int port=socket instanceof DatagramSocket u ? u.getLocalPort()
                    :socket instanceof ServerSocket t ? t.getLocalPort():-1;
            var lane=manager.lanes.get(s.lane());
            var active=lane==null?null:lane.current;
            boolean connected=active!=null && active.session.isOpen() && !manager.closing.get();
            result.add(new Endpoint(s.id(),s.kind(),s.protocol(),s.lane(),port,connected));
        }
        result.sort(Comparator.comparing(Endpoint::id));
        return List.copyOf(result);
    }
    public Optional<String> preferred(){return Optional.ofNullable(manager.profile.preferred());}
    public boolean stopped(){return manager.stopped.getCount()==0;}
    public long rttMillis(){return manager.rttMillis;}
    public void awaitStop()throws Exception{manager.awaitStop();}
    @Override public void close(){manager.close();}
}
