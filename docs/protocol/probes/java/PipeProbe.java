import com.google.gson.JsonObject;
import com.google.gson.JsonParser;
import com.sun.jna.Native;
import com.sun.jna.Pointer;
import com.sun.jna.WString;
import com.sun.jna.ptr.IntByReference;
import com.sun.jna.win32.StdCallLibrary;
import java.io.*;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;

// Java 17 Windows interoperability probe. The harness supplies a trusted PID and image path.
public final class PipeProbe implements AutoCloseable {
    interface Win extends StdCallLibrary {
        Pointer CreateFileW(WString path, int access, int share, Pointer security, int mode, int flags, Pointer template);
        boolean GetNamedPipeServerProcessId(Pointer pipe, IntByReference pid);
        boolean WriteFile(Pointer pipe, byte[] data, int size, IntByReference n, Pointer async);
        boolean ReadFile(Pointer pipe, byte[] data, int size, IntByReference n, Pointer async);
        boolean CloseHandle(Pointer pipe);
        boolean WaitNamedPipeW(WString name, int timeout);
    }

    private static final Win WIN = Native.load("kernel32", Win.class);
    private final Pointer pipe;

    PipeProbe(String name, int expectedPid, Path expectedImage) throws IOException {
        var path = new WString(name);
        Pointer handle;
        long deadline = System.nanoTime() + 3_000_000_000L;
        while (true) {
            handle = WIN.CreateFileW(path, 0xc0000000, 0, null, 3, 0x110000, null);
            if (Pointer.nativeValue(handle) != -1L) break;
            if (Native.getLastError() != 231 || System.nanoTime() > deadline || !WIN.WaitNamedPipeW(path, 1000))
                throw new IOException("open pipe: " + Native.getLastError());
        }
        pipe = handle;
        var pid = new IntByReference();
        try {
            if (!WIN.GetNamedPipeServerProcessId(pipe, pid) || pid.getValue() != expectedPid)
                throw new IOException("pipe PID mismatch");
            var image = ProcessHandle.of(expectedPid).orElseThrow().info().command().orElseThrow();
            if (!Files.isSameFile(Path.of(image), expectedImage)) throw new IOException("pipe image mismatch");
        } catch (Exception e) {
            close();
            throw e;
        }
    }

    public void close() { WIN.CloseHandle(pipe); }

    private void send(byte[] data) throws IOException {
        var n = new IntByReference();
        if (!WIN.WriteFile(pipe, data, data.length, n, null) || n.getValue() != data.length)
            throw new IOException("write failed: " + Native.getLastError());
    }

    private byte[] read(int length) throws IOException {
        if (length < 1 || length > 262144) throw new IOException("bad size");
        var out = new byte[length];
        var n = new IntByReference();
        for (int pos = 0; pos < length;) {
            var part = new byte[length - pos];
            if (!WIN.ReadFile(pipe, part, part.length, n, null)) {
                int error = Native.getLastError();
                if (error == 109 || error == 233) throw new EOFException();
                throw new IOException("read failed: " + error);
            }
            if (n.getValue() == 0) throw new EOFException();
            System.arraycopy(part, 0, out, pos, n.getValue());
            pos += n.getValue();
        }
        return out;
    }

    private static void frame(DataOutputStream stream, String json) throws IOException {
        var bytes = json.getBytes(StandardCharsets.UTF_8);
        stream.writeInt(bytes.length);
        stream.write(bytes);
    }

    private void verify(String request, int code, String instance) throws IOException {
        int size = ByteBuffer.wrap(read(4)).getInt();
        JsonObject r = JsonParser.parseString(new String(read(size), StandardCharsets.UTF_8)).getAsJsonObject();
        if (!r.get("jsonrpc").getAsString().equals("2.0")) throw new IOException("bad JSON-RPC");
        if (code != 0) {
            var error = r.getAsJsonObject("error");
            if (error.get("code").getAsInt() != code || !error.getAsJsonObject("data").has("reason"))
                throw new IOException("wrong error");
            return;
        }
        var req = JsonParser.parseString(request).getAsJsonObject();
        var result = r.getAsJsonObject("result");
        if (!req.get("id").equals(r.get("id")) || !result.get("daemonId").getAsString().equals(instance))
            throw new IOException("wrong identity or request ID");
        if (req.get("method").getAsString().equals("hello") ? result.get("version").getAsInt() != 1
                : !result.get("state").getAsString().equals("probe")) throw new IOException("unexpected reply");
    }

    private void run(String[] test, String hello, String instance) throws IOException {
        if (test[1].equals("close")) {
            send(ByteBuffer.allocate(4).putInt(Integer.parseInt(test[2])).array());
            if (test[0].equals("truncated")) { send(new byte[]{1}); return; }
            try { read(1); throw new IOException("expected disconnect"); } catch (EOFException ok) { return; }
        }
        boolean multi = test[0].equals("status") || test[0].equals("unknown");
        var bytes = new ByteArrayOutputStream();
        var out = new DataOutputStream(bytes);
        if (multi) frame(out, hello);
        frame(out, test[2]);
        if (test[0].equals("fragment")) {
            for (byte b : bytes.toByteArray()) send(new byte[]{b});
        } else send(bytes.toByteArray());
        if (multi) verify(hello, 0, instance);
        verify(test[2], Integer.parseInt(test[1]), instance);
    }

    public static void main(String[] args) throws Exception {
        String hello = null;
        int count = 0;
        for (String line : Files.readAllLines(Path.of(args[0]))) {
            String[] test = line.split("\t");
            if (test[0].equals("hello")) hello = test[2];
            try (var c = new PipeProbe(args[1], Integer.parseInt(args[2]), Path.of(args[4]))) {
                c.run(test, hello, args[3]);
            }
            count++;
        }
        System.out.println("PASS Java " + count);
    }
}
