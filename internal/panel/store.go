package panel

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"modernc.org/sqlite"
	"sync/atomic"
)

//go:embed schema.sql
var schema string

const DBVersion = 1

type store struct {
	db                      *sql.DB
	lock                    *os.File
	blocked                 atomic.Bool
	dbIdentity, keyIdentity os.FileInfo
	box                     cipher.AEAD
	key                     []byte
	dir                     string
}
type queryer interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
	Exec(string, ...any) (sql.Result, error)
}

func unix() int64 { return time.Now().Unix() }
func token(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
func hexToken(n int) string  { b := make([]byte, n); rand.Read(b); return hex.EncodeToString(b) }
func digest(s string) string { d := sha256.Sum256([]byte(s)); return hex.EncodeToString(d[:]) }
func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func encode(v any) string {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return string(b)
}
func (s *store) ref(parts ...string) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}
func (s *store) seal(tag, plain string) []byte {
	return s.box.Seal(nil, nil, []byte(plain), []byte(tag))
}
func (s *store) open(tag string, value []byte) (string, error) {
	data, err := s.box.Open(nil, nil, value, []byte(tag))
	return string(data), err
}
func (s *store) close() {
	if s.db != nil {
		s.db.Close()
	}
	if s.lock != nil {
		s.lock.Close()
	}
}
func privateFile(name string, content []byte) error {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Write(content); err != nil {
		return err
	}
	return f.Sync()
}
func openStore(dir string) (*store, error) { return openStoreMode(dir, true) }
func openStoreMode(dir string, recoverSession bool) (s *store, err error) {
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if info, e := os.Lstat(dir); e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("面板目录必须独立且权限为 0700")
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".owner.lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	holder := &store{dir: dir, lock: lock}
	defer func() {
		if err != nil {
			holder.close()
		}
	}()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return nil, errors.New("数据目录已有运行中的管理台")
	}
	path := filepath.Join(dir, "panel.sqlite")
	keyFile := filepath.Join(dir, "panel.key")
	original, de := os.Lstat(path)
	ki, ke := os.Lstat(keyFile)
	newVolume := errors.Is(ke, os.ErrNotExist) && errors.Is(de, os.ErrNotExist)
	if newVolume && !recoverSession {
		return nil, errors.New("已有数据目录必需")
	}
	if newVolume {
		if st, e := lock.Stat(); e != nil || st.Size() > 0 {
			return nil, errors.New("已初始化的面板缺失完整账本，拒绝自动重置")
		}
		key := make([]byte, 32)
		rand.Read(key)
		if err = privateFile(keyFile, key); err != nil {
			return nil, err
		}
		if err = privateFile(path, nil); err != nil {
			return nil, err
		}
	} else if ke != nil || de != nil || original.Size() == 0 || !ki.Mode().IsRegular() || ki.Mode().Perm()&0077 != 0 {
		return nil, errors.New("面板密钥或账本缺失，拒绝自动重置")
	}
	if st, e := os.Lstat(path); e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
		return nil, errors.New("账本权限异常")
	}
	holder.dbIdentity, err = os.Lstat(path)
	if err != nil {
		return nil, err
	}
	holder.keyIdentity, err = os.Lstat(keyFile)
	if err != nil {
		return nil, err
	}
	holder.key, err = os.ReadFile(keyFile)
	if err != nil || len(holder.key) != 32 {
		return nil, errors.New("密钥读取失败")
	}
	block, err := aes.NewCipher(holder.key)
	if err != nil {
		return nil, err
	}
	holder.box, err = cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: path}
	holder.db, err = sql.Open("sqlite", u.String()+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	holder.db.SetMaxOpenConns(1)
	holder.db.SetMaxIdleConns(1)
	if err = holder.migrate(newVolume, recoverSession); err != nil {
		return nil, err
	}
	if st, e := lock.Stat(); e != nil {
		return nil, e
	} else if st.Size() == 0 {
		if _, e = lock.WriteString("pal-console-v1"); e != nil {
			return nil, e
		}
		if e = lock.Sync(); e != nil {
			return nil, e
		}
	}
	return holder, nil
}

// A lost or replaced ledger is never a new deployment. Stop mutations until
// a host operator repairs storage and restarts the panel.
func (s *store) healthy() bool {
	if s.blocked.Load() {
		return false
	}
	for name, want := range map[string]os.FileInfo{"panel.key": s.keyIdentity, "panel.sqlite": s.dbIdentity} {
		got, e := os.Lstat(filepath.Join(s.dir, name))
		if e != nil || !got.Mode().IsRegular() || !os.SameFile(got, want) || got.Mode().Perm()&0077 != 0 || name == "panel.key" && (got.Size() != 32 || !got.ModTime().Equal(want.ModTime())) {
			s.blocked.Store(true)
			return false
		}
	}
	return true
}
func (s *store) tx(fn func(*sql.Tx) error) (err error) {
	if !s.healthy() {
		return dbFault
	}
	defer func() {
		var se *sqlite.Error
		if errors.As(err, &se) {
			switch se.Code() & 255 {
			case 8, 10, 11, 13, 14, 26:
				s.blocked.Store(true)
			}
		}
	}()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *store) migrate(newVolume, recoverSession bool) error {
	var v int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v == 0 && !newVolume {
		return errors.New("已有账本版本无效，拒绝自动初始化")
	}
	if v > DBVersion {
		return fmt.Errorf("账本需要较新版本的管理台 (%d)", v)
	}
	magic := s.ref("panel-ledger-v1")
	return s.tx(func(tx *sql.Tx) error {
		if v == 0 {
			if _, err := tx.Exec(schema); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT INTO meta(k,v) VALUES('key_check',?)", magic); err != nil {
				return err
			}
		}
		var check string
		if err := tx.QueryRow("SELECT v FROM meta WHERE k='key_check'").Scan(&check); err != nil || !equal(magic, check) {
			return errors.New("面板密钥与账本不匹配")
		}
		if !recoverSession {
			return nil
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS audit_time ON audit(at)"); err != nil {
			return err
		}
		// No post-crash automatic continuation, even on a successful DB upgrade.
		_, err := tx.Exec(`DELETE FROM sessions;
   UPDATE lines SET state='unknown',reason='进程中断，需人工核实' WHERE state='sending';
   UPDATE lines SET state='skipped',reason='重启后不自动续发' WHERE state='queued';
   UPDATE orders SET state='closed' WHERE state IN ('running','paused');
   UPDATE orders SET state='expired' WHERE state='preview';`)
		return err
	})
}
func changed(r sql.Result, err error) bool {
	if err != nil {
		return false
	}
	n, e := r.RowsAffected()
	return e == nil && n == 1
}
func audit(db queryer, actor, site, action, target, result string) error {
	_, err := db.Exec("INSERT INTO audit(at,actor,site,action,target,result) VALUES(?,?,?,?,?,?)", unix(), actor, site, action, target, result)
	return err
}
func (s *store) cleanup() {
	now := unix()
	s.tx(func(tx *sql.Tx) error {
		for _, statement := range []struct {
			sql string
			v   int64
		}{
			{"DELETE FROM sessions WHERE expires<?", now}, {"DELETE FROM invites WHERE expires<?", now},
			{"UPDATE orders SET state='expired' WHERE state='preview' AND expires<?", now},
			{"DELETE FROM orders WHERE state='expired' AND created<?", now - 86400*14},
			{"UPDATE details SET content=NULL WHERE sample<? AND content IS NOT NULL", now - 86400*7},
			{"DELETE FROM events WHERE at<?", now - 86400*30}, {"DELETE FROM samples WHERE at<?", now - 86400*7},
			{"DELETE FROM audit WHERE at<?", now - 86400*180},
		} {
			if _, e := tx.Exec(statement.sql, statement.v); e != nil {
				return e
			}
		}
		return nil
	})
}
