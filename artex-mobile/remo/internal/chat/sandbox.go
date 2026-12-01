package chat

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	fenceRe  = regexp.MustCompile("(?s)```[ \t]*([A-Za-z0-9+#]*)[ \t]*\n(.*?)```")
	attachRe = regexp.MustCompile("(?s)📎 ([^\n]+)\n```[ \t]*\n(.*?)```")
	runIntRe = regexp.MustCompile(`شغّ?ل|جرّ?ب|نفّ?ذ|\brun\b|\bexecute\b`)
)

// minimalEnv is all a sample program gets: no tokens, no repo or account credentials.
func minimalEnv(dir string) []string {
	return []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=" + dir, "LANG=C.UTF-8", "PYTHONDONTWRITEBYTECODE=1"}
}

// landlockLauncher applies Landlock (kernel LSM) to itself, then execs the sample.
// Landlock needs no root and no mount namespace: the Codespace blocks mount namespaces,
// so this is the only real way to hide the repo, home and credentials from a sample.
const landlockLauncher = `import ctypes, os, sys
FS_EXEC=1;FS_WRITE=2;FS_READ=4;FS_RDIR=8;FS_RMDIR=16;FS_RMFILE=32;FS_MKCHR=64;FS_MKDIR=128;FS_MKREG=256;FS_MKSOCK=512;FS_MKFIFO=1024;FS_MKBLK=2048;FS_MKSYM=4096;FS_REFER=8192;FS_TRUNC=16384
libc=ctypes.CDLL(None,use_errno=True)
class RS(ctypes.Structure): _fields_=[("fs",ctypes.c_uint64),("net",ctypes.c_uint64)]
class PB(ctypes.Structure): _pack_=1; _fields_=[("acc",ctypes.c_uint64),("fd",ctypes.c_int32)]
abi=libc.syscall(444,None,ctypes.c_size_t(0),ctypes.c_uint32(1))
if abi<1:
    print("lk-fail: no landlock"); sys.exit(98)
fs=FS_EXEC|FS_WRITE|FS_READ|FS_RDIR|FS_RMDIR|FS_RMFILE|FS_MKCHR|FS_MKDIR|FS_MKREG|FS_MKSOCK|FS_MKFIFO|FS_MKBLK|FS_MKSYM
if abi>=2: fs|=FS_REFER
if abi>=3: fs|=FS_TRUNC
rs=RS(fs,0); size=8
if abi>=4:
    rs.net=3; size=16
fd=libc.syscall(444,ctypes.byref(rs),ctypes.c_size_t(size),ctypes.c_uint32(0))
if fd<0:
    print("lk-fail: create_ruleset errno",ctypes.get_errno()); sys.exit(98)
work=os.getcwd()
RO=FS_EXEC|FS_READ|FS_RDIR
RW=RO|FS_WRITE|FS_RMDIR|FS_RMFILE|FS_MKDIR|FS_MKREG|FS_MKSYM|FS_REFER|FS_TRUNC
def rule(path,mask):
    try: p=os.open(path,os.O_PATH|os.O_CLOEXEC)
    except OSError: return
    a=PB(mask,p)
    libc.syscall(445,ctypes.c_int(fd),ctypes.c_int(1),ctypes.byref(a),ctypes.c_uint32(0))
    os.close(p)
for d in ["/usr","/lib","/lib64","/bin","/sbin","/etc","/proc"]: rule(d,RO)
rule("/dev",RW); rule(work,RW)
for d in os.environ.get("LK_RO","").split(":"):
    if d: rule(d,RO)
if libc.prctl(ctypes.c_int(38),ctypes.c_ulong(1),ctypes.c_ulong(0),ctypes.c_ulong(0),ctypes.c_ulong(0))!=0:
    print("lk-fail: prctl"); sys.exit(98)
if libc.syscall(446,ctypes.c_int(fd),ctypes.c_uint32(0))!=0:
    print("lk-fail: restrict errno",ctypes.get_errno()); sys.exit(98)
os.close(fd)
p=sys.argv[1]
if "/" not in p:
    import shutil
    p=shutil.which(p) or p
os.execv(p,sys.argv[1:])
`

type sandboxResult struct {
	Out       string
	Exit      int
	Isolation string
	Took      time.Duration
}

// runSample runs one small python or node program in a throwaway directory, with
// an empty environment, a 10 second limit, capped output, and the strongest
// isolation this machine allows (bubblewrap with no network, else a network
// namespace, else none). It reports which one it really used.
func runSample(ctx context.Context, lang, code string) (sandboxResult, error) {
	var interp, file string
	switch lang {
	case "python":
		interp, file = "python3", "main.py"
	case "node":
		interp, file = "node", "main.js"
	default:
		return sandboxResult{}, fmt.Errorf("لغة مش مدعومة: %s", lang)
	}
	// resolve the interpreter to an absolute path: node may live outside /usr (nvm)
	roDir := "/usr"
	if ip, lerr := exec.LookPath(interp); lerr == nil {
		if r, e := filepath.EvalSymlinks(ip); e == nil {
			ip = r
		}
		interp = ip
		roDir = filepath.Dir(filepath.Dir(ip))
	}
	dir, err := os.MkdirTemp("", "artex-run-")
	if err != nil {
		return sandboxResult{}, err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, file), []byte(code), 0o600); err != nil {
		return sandboxResult{}, err
	}
	lkPath := filepath.Join(dir, "lk.py")
	if err := os.WriteFile(lkPath, []byte(landlockLauncher), 0o600); err != nil {
		return sandboxResult{}, err
	}
	type attempt struct {
		name string
		argv []string
		cwd  string
	}
	attempts := []attempt{
		{"bubblewrap (من غير شبكة، ملفات قراءة فقط، بيئة فاضية)", []string{"bwrap", "--unshare-all", "--die-with-parent", "--ro-bind", "/usr", "/usr", "--symlink", "usr/bin", "/bin", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--bind", dir, "/work", "--chdir", "/work", interp, file}, ""},
		{"landlock + شبكة معزولة: /workspaces و/home و/root وكل حاجة بره مجلد التشغيل مقفولة (قراءة وكتابة)", []string{"unshare", "-rn", "python3", "lk.py", interp, file}, dir},
		{"unshare (شبكة معزولة، بيئة فاضية، /workspaces و/home و/root مخفية، /proc منفصل)", []string{"unshare", "-rnm", "--pid", "--fork", "--mount-proc", "sh", "-c", `for d in /workspaces /home /root /vscode /mnt /var/run/secrets; do if [ -d "$d" ]; then mount -t tmpfs tmpfs "$d" || { echo "unshare: mount-failed $d"; exit 97; }; fi; done; exec ` + interp + " " + file}, dir},
		{"unshare (من غير شبكة، بيئة فاضية، الملفات لسه مقروءة)", []string{"unshare", "-rn", interp, file}, dir},
		{"من غير عزل شبكة (بيئة فاضية ومجلد مؤقت بس)", []string{interp, file}, dir},
	}
	var last sandboxResult
	for i, a := range attempts {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		cmd := exec.CommandContext(cctx, a.argv[0], a.argv[1:]...)
		cmd.Dir = a.cwd
		cmd.Env = append(minimalEnv(dir), "LK_RO="+roDir)
		var buf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &buf, &buf
		t0 := time.Now()
		err := cmd.Run()
		took := time.Since(t0)
		timedOut := cctx.Err() != nil
		cancel()
		out := buf.String()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				code = -1
			}
		}
		if timedOut {
			out += "\n[اتقفل بعد 10 ثواني]"
		}
		if r := []rune(out); len(r) > 3000 {
			out = string(r[:3000]) + "\n[…اتقص]"
		}
		last = sandboxResult{Out: out, Exit: code, Isolation: a.name, Took: took}
		// the wrapper itself failed (missing binary or no permission): try the next one
		wrapperFailed := i < len(attempts)-1 && !timedOut && code != 0 && (strings.Contains(out, "bwrap:") || strings.Contains(out, "unshare:") || strings.Contains(out, "lk-fail") || strings.Contains(out, "executable file not found") || code == -1)
		if !wrapperFailed {
			return last, nil
		}
	}
	return last, nil
}

// sandboxReply runs a fenced code sample when the user asks to run it.
func (w *Worker) sandboxReply(ctx context.Context, userText string) (string, bool) {
	if !runIntRe.MatchString(userText) {
		return "", false
	}
	m := fenceRe.FindStringSubmatch(userText)
	if am := attachRe.FindStringSubmatch(userText); am != nil {
		// an attached file arrives inlined as "📎 name" plus a fenced block: pick the language from its extension
		name := strings.ToLower(strings.TrimSpace(am[1]))
		switch {
		case strings.HasSuffix(name, ".py"):
			m = []string{"", "python", am[2]}
		case strings.HasSuffix(name, ".js"), strings.HasSuffix(name, ".mjs"):
			m = []string{"", "node", am[2]}
		}
	}
	if m == nil {
		return "", false
	}
	lang := strings.ToLower(m[1])
	switch lang {
	case "python", "py", "python3":
		lang = "python"
	case "js", "javascript", "node":
		lang = "node"
	default:
		if strings.Contains(m[2], "print(") || strings.Contains(m[2], "def ") || strings.Contains(m[2], "import ") {
			lang = "python"
		} else if strings.Contains(m[2], "console.log") {
			lang = "node"
		} else {
			return "", false
		}
	}
	res, err := runSample(ctx, lang, m[2])
	if err != nil {
		return "ما قدرتش أشغّل العينة: " + err.Error(), true
	}
	return fmt.Sprintf("نتيجة التشغيل الفعلي (%s)\nالعزل اللي اتطبق فعلاً: %s\nexit=%d، الزمن: %.1f ثانية\nالمخرجات:\n%s", lang, res.Isolation, res.Exit, res.Took.Seconds(), strings.TrimSpace(res.Out)), true
}
