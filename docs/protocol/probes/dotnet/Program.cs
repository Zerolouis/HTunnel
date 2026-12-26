using System.Buffers.Binary;
using System.Diagnostics;
using System.IO.Pipes;
using System.Runtime.InteropServices;
using System.Text;
using System.Text.Json.Nodes;
using Microsoft.Win32.SafeHandles;

[DllImport("kernel32.dll", SetLastError = true)]
static extern bool GetNamedPipeServerProcessId(SafePipeHandle handle, out uint pid);

static void Frame(Stream stream, string json)
{
    byte[] data = Encoding.UTF8.GetBytes(json);
    Span<byte> prefix = stackalloc byte[4];
    BinaryPrimitives.WriteInt32BigEndian(prefix, data.Length);
    stream.Write(prefix);
    stream.Write(data);
}

static void Verify(Stream stream, string request, int code, string instance)
{
    Span<byte> prefix = stackalloc byte[4];
    stream.ReadExactly(prefix);
    int size = BinaryPrimitives.ReadInt32BigEndian(prefix);
    if (size is <= 0 or > 262144) throw new InvalidDataException("bad size");
    byte[] body = new byte[size];
    stream.ReadExactly(body);
    var reply = JsonNode.Parse(body)!;
    if ((string?)reply["jsonrpc"] != "2.0") throw new InvalidDataException("bad JSON-RPC");
    if (code != 0)
    {
        if ((int?)reply["error"]?["code"] != code || reply["error"]?["data"]?["reason"] is null)
            throw new InvalidDataException("wrong error");
        return;
    }
    var req = JsonNode.Parse(request)!;
    var result = reply["result"]!;
    if (!JsonNode.DeepEquals(req["id"], reply["id"]) || (string?)result["daemonId"] != instance)
        throw new InvalidDataException("wrong identity or request ID");
    if ((string?)req["method"] == "hello" ? (int?)result["version"] != 1 : (string?)result["state"] != "probe")
        throw new InvalidDataException("unexpected reply");
}

string hello = "";
int count = 0;
foreach (string line in File.ReadLines(args[0]))
{
    string[] test = line.Split('\t');
    if (test[0] == "hello") hello = test[2];
    using var pipe = new NamedPipeClientStream(".", args[1].Substring(@"\\.\pipe\".Length),
        PipeDirection.InOut, PipeOptions.CurrentUserOnly, System.Security.Principal.TokenImpersonationLevel.Identification);
    pipe.Connect(3000);
    if (!GetNamedPipeServerProcessId(pipe.SafePipeHandle, out uint pid) || pid != uint.Parse(args[2]))
        throw new InvalidDataException("pipe PID mismatch");
    using var daemon = Process.GetProcessById((int)pid);
    if (!String.Equals(daemon.MainModule?.FileName, Path.GetFullPath(args[4]), StringComparison.OrdinalIgnoreCase))
        throw new InvalidDataException("pipe image mismatch");
    if (test[1] == "close")
    {
        byte[] prefix = new byte[4];
        BinaryPrimitives.WriteInt32BigEndian(prefix, int.Parse(test[2]));
        pipe.Write(prefix);
        if (test[0] == "truncated") pipe.WriteByte(1);
        else if (pipe.ReadByte() != -1) throw new InvalidDataException("expected disconnect");
    }
    else
    {
        using var buffer = new MemoryStream();
        bool multi = test[0] is "status" or "unknown";
        if (multi) Frame(buffer, hello);
        Frame(buffer, test[2]);
        if (test[0] == "fragment")
            foreach (byte b in buffer.ToArray()) pipe.WriteByte(b);
        else pipe.Write(buffer.ToArray());
        if (multi) Verify(pipe, hello, 0, args[3]);
        Verify(pipe, test[2], int.Parse(test[1]), args[3]);
    }
    count++;
}
Console.WriteLine($"PASS C# {count}");
