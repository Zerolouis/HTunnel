package htunnel;

import java.io.*;
import java.net.*;
import java.util.*;
import java.util.concurrent.*;
import org.apache.sshd.client.channel.AsyncCapableClientChannel;
import org.apache.sshd.client.future.DefaultOpenFuture;
import org.apache.sshd.client.future.OpenFuture;
import org.apache.sshd.common.SshConstants;
import org.apache.sshd.common.session.ConnectionService;

final class UdpForwarder implements Runnable {
    static final int MAX=16384;
    record Packet(long stamp,byte[] data) {}

    static final class Channel extends AsyncCapableClientChannel {
        private final String id;
        Channel(String id){super("direct-udp"+Transport.NS,false);this.id=id;}
        @Override public synchronized OpenFuture open() throws IOException {
            if (isClosing())throw new IOException("Channel closed");
            openFuture=new DefaultOpenFuture(id,futureLock);
            var b=getSession().createBuffer(SshConstants.SSH_MSG_CHANNEL_OPEN);
            b.putString(getChannelType());
            b.putUInt(getChannelId());
            b.putUInt(getLocalWindow().getSize());
            b.putUInt(getLocalWindow().getPacketSize());
            b.putString(id);
            writePacket(b);
            return openFuture;
        }
    }

    final Manager manager;
    final DatagramSocket socket;
    final Manager.Lane lane;
    final Transport.Service service;
    final ConcurrentMap<SocketAddress,Flow> flows=new ConcurrentHashMap<>();
    UdpForwarder(Manager m, DatagramSocket socket,Manager.Lane lane,Transport.Service service){
        this.manager=m;this.socket=socket;this.lane=lane;this.service=service;
    }

    final class Flow implements AutoCloseable {
        final SocketAddress source;
        final Channel channel=new Channel(service.id());
        final ArrayDeque<Packet> queue=new ArrayDeque<>();
        int bytes;
        volatile long last=System.nanoTime();
        volatile boolean closed;
        Flow(SocketAddress source){this.source=source;}

        synchronized void offer(byte[] data){
            if(closed)return;
            last=System.nanoTime();
            while(queue.size()>=32||bytes+data.length>65536)bytes-=queue.remove().data.length;
            queue.add(new Packet(last,data));bytes+=data.length;
            notifyAll();
        }

        synchronized Packet take() throws InterruptedException {
            while(!closed&&queue.isEmpty())wait();
            if(closed)return null;
            Packet p=queue.remove();bytes-=p.data.length;return p;
        }
        void start(){
            try {
                var t=lane.require(service);
                t.session.getService(ConnectionService.class).registerChannel(channel);
                channel.open().verify(Transport.WAIT);
                manager.io.execute(this::read);
                var out=new DataOutputStream(channel.getInvertedIn());
                while(!closed){
                    var item=take();
                    if(item==null)break;
                    if(System.nanoTime()-item.stamp>100_000_000L)continue;
                    out.writeShort(item.data.length);out.write(item.data);out.flush();
                }
            }catch(Exception e){
                if(!closed)System.err.println("UDP_CLOSED "+service.id());
            }finally{close();}
        }
        void read(){
            try {
                var in=new DataInputStream(channel.getInvertedOut());
                byte[] data=new byte[MAX];
                while(!closed){
                    int n=in.readUnsignedShort();
                    if(n>MAX)break;
                    in.readFully(data,0,n);
                    last=System.nanoTime();
                    socket.send(new DatagramPacket(data,n,source));
                }
            }catch(IOException ended){/* peer disconnected */}
            finally{close();}
        }
        @Override public void close(){
            synchronized(this){if(closed)return;closed=true;notifyAll();}
            flows.remove(source,this);
            manager.datagrams.release();
            channel.close(true);
        }
    }

    @Override public void run(){
        long next=0;
        try{
            socket.setSoTimeout(1000);
            byte[] buf=new byte[MAX+1];
            while(!socket.isClosed()){
                long now=System.nanoTime();
                if(now>=next){
                    for(var f:flows.values())if(now-f.last>TimeUnit.SECONDS.toNanos(90))f.close();
                    next=now+TimeUnit.SECONDS.toNanos(1);
                }
                var p=new DatagramPacket(buf,buf.length);
                try{socket.receive(p);}catch(SocketTimeoutException idle){continue;}
                if(p.getLength()>MAX)continue;
                var source=p.getSocketAddress();
                Flow f=flows.get(source);
                if(f==null){
                    if(!manager.datagrams.tryAcquire())continue;
                    f=new Flow(source);flows.put(source,f);
                    manager.io.execute(f::start);
                }
                f.offer(Arrays.copyOf(buf,p.getLength()));
            }
        }catch(IOException e){
            if(!socket.isClosed())System.err.println("LISTENER_CLOSED "+service.id());
        }finally{
            for(var f:flows.values())f.close();
            socket.close();
        }
    }
}
