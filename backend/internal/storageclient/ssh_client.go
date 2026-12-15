package storageclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

var validKeyRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

// SSHClient communicates with remote Linux storage servers exclusively over SSH/SFTP (port 22).
type SSHClient struct {
	defaultUser string
	defaultRoot string
	keyPath     string
}

// NewSSHClient creates an SSH/SFTP storage client using the provided private key path.
func NewSSHClient(keyPath, defaultUser, defaultRoot string) *SSHClient {
	if strings.TrimSpace(defaultUser) == "" {
		defaultUser = "ubuntu"
	}
	if strings.TrimSpace(defaultRoot) == "" {
		defaultRoot = "/srv/distributed-storage"
	}
	return &SSHClient{
		defaultUser: defaultUser,
		defaultRoot: strings.TrimRight(defaultRoot, "/"),
		keyPath:     strings.TrimSpace(keyPath),
	}
}

type sshTarget struct {
	user string
	addr string
	root string
}

func (c *SSHClient) parseTarget(rawURL string) (sshTarget, error) {
	s := strings.TrimSpace(rawURL)
	if !strings.Contains(s, "://") {
		s = "ssh://" + c.defaultUser + "@" + s + c.defaultRoot
	}
	u, err := url.Parse(s)
	if err != nil {
		return sshTarget{}, fmt.Errorf("parse ssh target %q: %w", rawURL, err)
	}
	user := c.defaultUser
	if u.User != nil && u.User.Username() != "" {
		user = u.User.Username()
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "22"
	}
	root := strings.TrimRight(u.Path, "/")
	if root == "" {
		root = c.defaultRoot
	}
	if host == "" {
		return sshTarget{}, fmt.Errorf("missing host in ssh target %q", rawURL)
	}
	return sshTarget{
		user: user,
		addr: net.JoinHostPort(host, port),
		root: root,
	}, nil
}

func (c *SSHClient) dial(ctx context.Context, rawURL string) (*ssh.Client, *sftp.Client, sshTarget, error) {
	if c.keyPath == "" {
		return nil, nil, sshTarget{}, errors.New("SSH_PRIVATE_KEY_PATH is not configured")
	}
	keyBytes, err := os.ReadFile(c.keyPath)
	if err != nil {
		return nil, nil, sshTarget{}, fmt.Errorf("read SSH private key %s: %w", c.keyPath, err)
	}
	signer, err := ssh.ParsePrivateKey(keyBytes)
	if err != nil {
		return nil, nil, sshTarget{}, fmt.Errorf("parse SSH private key: %w", err)
	}

	target, err := c.parseTarget(rawURL)
	if err != nil {
		return nil, nil, sshTarget{}, err
	}

	cfg := &ssh.ClientConfig{
		User:            target.user,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // Lightsail/dynamic IP onboarding
		Timeout:         8 * time.Second,
	}

	d := net.Dialer{Timeout: 8 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", target.addr)
	if err != nil {
		return nil, nil, sshTarget{}, fmt.Errorf("ssh dial %s: %w", target.addr, err)
	}

	sshConn, chans, reqs, err := ssh.NewClientConn(conn, target.addr, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, nil, sshTarget{}, fmt.Errorf("ssh handshake %s: %w", target.addr, err)
	}
	client := ssh.NewClient(sshConn, chans, reqs)

	sftpCli, err := sftp.NewClient(client)
	if err != nil {
		_ = client.Close()
		return nil, nil, sshTarget{}, fmt.Errorf("open sftp session on %s: %w", target.addr, err)
	}
	return client, sftpCli, target, nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

// PublicKey returns the OpenSSH authorized_keys line for the API server's private key.
func (c *SSHClient) PublicKey() (string, error) {
	if c.keyPath == "" {
		return "", errors.New("SSH_PRIVATE_KEY_PATH is not configured")
	}
	keyBytes, err := os.ReadFile(c.keyPath)
	if err != nil {
		return "", fmt.Errorf("read SSH private key %s: %w", c.keyPath, err)
	}
	signer, err := ssh.ParsePrivateKey(keyBytes)
	if err != nil {
		return "", fmt.Errorf("parse SSH private key: %w", err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + " vaultsync-api", nil
}

// BootstrapNode connects once using a temporary bootstrap password or private key,
// installs the API server's public key into ~/.ssh/authorized_keys on the target node,
// creates the storage root directory, and verifies one-way key auth works.
func (c *SSHClient) BootstrapNode(ctx context.Context, rawURL, bootstrapPassword, bootstrapPrivateKey string) error {
	pubLine, err := c.PublicKey()
	if err != nil {
		return err
	}
	target, err := c.parseTarget(rawURL)
	if err != nil {
		return err
	}

	var authMethods []ssh.AuthMethod
	if strings.TrimSpace(bootstrapPrivateKey) != "" {
		bSigner, err := ssh.ParsePrivateKey([]byte(bootstrapPrivateKey))
		if err != nil {
			return fmt.Errorf("invalid bootstrap private key: %w", err)
		}
		authMethods = append(authMethods, ssh.PublicKeys(bSigner))
	}
	if bootstrapPassword != "" {
		authMethods = append(authMethods, ssh.Password(bootstrapPassword))
	}
	if len(authMethods) == 0 {
		return errors.New("bootstrap password or private key is required to auto-install SSH key")
	}

	cfg := &ssh.ClientConfig{
		User:            target.user,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         10 * time.Second,
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", target.addr)
	if err != nil {
		return fmt.Errorf("bootstrap ssh dial %s: %w", target.addr, err)
	}
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, target.addr, cfg)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("bootstrap ssh auth failed on %s: %w", target.addr, err)
	}
	client := ssh.NewClient(sshConn, chans, reqs)
	defer func() { _ = client.Close() }()

	sess, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("bootstrap ssh session on %s: %w", target.addr, err)
	}
	defer func() { _ = sess.Close() }()

	cmd := fmt.Sprintf(
		"mkdir -p ~/.ssh && chmod 700 ~/.ssh && touch ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys && (grep -qxF %s ~/.ssh/authorized_keys || printf '%%s\\n' %s >> ~/.ssh/authorized_keys) && ((sudo -n mkdir -p %s && sudo -n chown -R %s:%s %s) || mkdir -p %s)",
		shellQuote(pubLine),
		shellQuote(pubLine),
		shellQuote(target.root),
		shellQuote(target.user),
		shellQuote(target.user),
		shellQuote(target.root),
		shellQuote(target.root),
	)
	var stderr bytes.Buffer
	sess.Stderr = &stderr
	if err := sess.Run(cmd); err != nil {
		return fmt.Errorf("install public key on %s: %w (%s)", target.addr, err, strings.TrimSpace(stderr.String()))
	}
	_ = client.Close()

	// Verify one-way key auth works with Server #5's own key.
	verifyCli, verifySFTP, _, err := c.dial(ctx, rawURL)
	if err != nil {
		return fmt.Errorf("public key installed, but verification with API key failed: %w", err)
	}
	_ = verifySFTP.Close()
	_ = verifyCli.Close()
	return nil
}

func ensureDirsSFTP(sc *sftp.Client, root string) error {
	dirs := []string{
		path.Join(root, "files"),
		path.Join(root, "files", "folders"),
		path.Join(root, "temporary"),
		path.Join(root, "archive"),
		path.Join(root, "archive", "folders"),
		path.Join(root, "browse"),
		path.Join(root, "metadata", "files"),
		path.Join(root, "metadata", "folders"),
		path.Join(root, "metadata", "archive"),
	}
	for _, d := range dirs {
		if err := sc.MkdirAll(d); err != nil {
			return fmt.Errorf("mkdir %s: %w", d, err)
		}
	}
	return nil
}

func sanitizeBrowseSegment(seg string) string {
	seg = strings.TrimSpace(seg)
	seg = strings.ReplaceAll(seg, "/", "_")
	seg = strings.ReplaceAll(seg, "\\", "_")
	seg = strings.ReplaceAll(seg, "\x00", "")
	if seg == "" || seg == "." || seg == ".." {
		return ""
	}
	return seg
}

func browseFolderPath(root, logicalPath string) (string, bool) {
	parts := strings.Split(logicalPath, "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := sanitizeBrowseSegment(p); s != "" {
			clean = append(clean, s)
		}
	}
	if len(clean) == 0 {
		return "", false
	}
	return path.Join(append([]string{root, "browse"}, clean...)...), true
}

func readFolderMetaSFTP(sc *sftp.Client, root, folderID string) *FolderMetadata {
	if folderID == "" || validateKey(folderID) != nil {
		return nil
	}
	mf, err := sc.Open(path.Join(root, "metadata", "folders", folderID+".json"))
	if err != nil {
		return nil
	}
	defer mf.Close()
	var fm FolderMetadata
	if json.NewDecoder(mf).Decode(&fm) != nil {
		return nil
	}
	return &fm
}

func readObjectMetaSFTP(sc *sftp.Client, root, key string) *ObjectMetadata {
	mf, err := sc.Open(path.Join(root, "metadata", "files", key+".json"))
	if err != nil {
		return nil
	}
	defer mf.Close()
	var om ObjectMetadata
	if json.NewDecoder(mf).Decode(&om) != nil {
		return nil
	}
	return &om
}

func validateKey(k string) error {
	if !validKeyRe.MatchString(k) || k == "." || k == ".." {
		return fmt.Errorf("invalid storage key %q", k)
	}
	return nil
}

func (c *SSHClient) Health(ctx context.Context, node NodeTarget) (*HealthResponse, int, error) {
	start := time.Now()
	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return nil, latency, err
	}
	defer sftpCli.Close()
	defer sshCli.Close()

	if err := ensureDirsSFTP(sftpCli, target.root); err != nil {
		return nil, latency, err
	}

	var totalBytes, usedBytes, freeBytes int64
	sess, err := sshCli.NewSession()
	if err == nil {
		out, cmdErr := sess.Output(fmt.Sprintf("df -B1 '%s' | tail -n 1", strings.ReplaceAll(target.root, "'", "'\\''")))
		_ = sess.Close()
		if cmdErr == nil {
			fields := strings.Fields(string(out))
			if len(fields) >= 4 {
				totalBytes, _ = strconv.ParseInt(fields[1], 10, 64)
				usedBytes, _ = strconv.ParseInt(fields[2], 10, 64)
				freeBytes, _ = strconv.ParseInt(fields[3], 10, 64)
			}
		}
	}

	return &HealthResponse{
		Status:     "healthy",
		NodeName:   target.addr,
		Role:       node.Role,
		TotalBytes: totalBytes,
		UsedBytes:  usedBytes,
		FreeBytes:  freeBytes,
		Timestamp:  time.Now().UTC(),
	}, latency, nil
}

func (c *SSHClient) PutObject(ctx context.Context, node NodeTarget, key, expectedSHA256, folderID, filename string, _ int64, body io.Reader) (*ObjectMetadata, error) {
	if node.Role == "archive" {
		return nil, fmt.Errorf("%w: cannot write active objects to archive node", ErrForbidden)
	}
	if err := validateKey(key); err != nil {
		return nil, err
	}
	if folderID != "" {
		if err := validateKey(folderID); err != nil {
			return nil, err
		}
	}

	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	if err != nil {
		return nil, err
	}
	defer sftpCli.Close()
	defer sshCli.Close()

	if err := ensureDirsSFTP(sftpCli, target.root); err != nil {
		return nil, err
	}

	destPath := path.Join(target.root, "files", key)
	metaPath := path.Join(target.root, "metadata", "files", key+".json")
	size, actualSHA, err := streamAtomicSFTP(sftpCli, target.root, destPath, expectedSHA256, body)
	if err != nil {
		return nil, err
	}

	meta := &ObjectMetadata{
		Key:            key,
		FolderID:       folderID,
		Filename:       filename,
		SizeBytes:      size,
		SHA256Checksum: actualSHA,
		StoredAt:       time.Now().UTC(),
	}
	if err := writeJSONAtomicSFTP(sftpCli, target.root, metaPath, meta); err != nil {
		return nil, err
	}

	// Best-effort human-readable symlink under /srv/distributed-storage/browse/<FolderName>/<FileName>
	if safeName := sanitizeBrowseSegment(filename); safeName != "" {
		browseDir := path.Join(target.root, "browse")
		if fm := readFolderMetaSFTP(sftpCli, target.root, folderID); fm != nil {
			if fp, ok := browseFolderPath(target.root, fm.LogicalPath); ok {
				browseDir = fp
			}
		}
		if sftpCli.MkdirAll(browseDir) == nil {
			linkPath := path.Join(browseDir, safeName)
			_ = sftpCli.Remove(linkPath)
			_ = sftpCli.Symlink(destPath, linkPath)
		}
	}
	return meta, nil
}

func (c *SSHClient) GetObject(ctx context.Context, node NodeTarget, key string) (io.ReadCloser, int64, string, error) {
	if node.Role == "archive" {
		return nil, 0, "", fmt.Errorf("%w: archive node does not serve active objects", ErrForbidden)
	}
	if err := validateKey(key); err != nil {
		return nil, 0, "", err
	}
	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	if err != nil {
		return nil, 0, "", err
	}

	dataPath := path.Join(target.root, "files", key)
	f, err := sftpCli.Open(dataPath)
	if err != nil {
		_ = sftpCli.Close()
		_ = sshCli.Close()
		if os.IsNotExist(err) {
			return nil, 0, "", ErrNotFound
		}
		return nil, 0, "", err
	}
	st, err := f.Stat()
	var size int64
	if err == nil {
		size = st.Size()
	}

	var sum string
	metaPath := path.Join(target.root, "metadata", "files", key+".json")
	if mf, mErr := sftpCli.Open(metaPath); mErr == nil {
		var meta ObjectMetadata
		if json.NewDecoder(mf).Decode(&meta) == nil {
			sum = meta.SHA256Checksum
		}
		_ = mf.Close()
	}

	return &sshReadCloser{file: f, sftpCli: sftpCli, sshCli: sshCli}, size, sum, nil
}

func (c *SSHClient) VerifyObject(ctx context.Context, node NodeTarget, key, expectedSHA256 string) (*VerifyResult, error) {
	if err := validateKey(key); err != nil {
		return nil, err
	}
	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	if err != nil {
		return nil, err
	}
	defer sftpCli.Close()
	defer sshCli.Close()

	return verifyRemoteFile(sshCli, sftpCli, key, path.Join(target.root, "files", key), expectedSHA256)
}

func (c *SSHClient) DeleteObject(ctx context.Context, node NodeTarget, key string) error {
	if node.Role == "archive" {
		return fmt.Errorf("%w: cannot delete active objects on archive node", ErrForbidden)
	}
	if err := validateKey(key); err != nil {
		return err
	}
	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	if err != nil {
		return err
	}
	defer sftpCli.Close()
	defer sshCli.Close()

	// Remove human-readable symlink before deleting metadata
	if om := readObjectMetaSFTP(sftpCli, target.root, key); om != nil {
		if safeName := sanitizeBrowseSegment(om.Filename); safeName != "" {
			browseDir := path.Join(target.root, "browse")
			if fm := readFolderMetaSFTP(sftpCli, target.root, om.FolderID); fm != nil {
				if fp, ok := browseFolderPath(target.root, fm.LogicalPath); ok {
					browseDir = fp
				}
			}
			_ = sftpCli.Remove(path.Join(browseDir, safeName))
		}
	}

	_ = sftpCli.Remove(path.Join(target.root, "files", key))
	_ = sftpCli.Remove(path.Join(target.root, "metadata", "files", key+".json"))
	return nil
}

func (c *SSHClient) ListObjects(ctx context.Context, node NodeTarget) ([]ObjectMetadata, error) {
	if node.Role == "archive" {
		return []ObjectMetadata{}, nil
	}
	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	if err != nil {
		return nil, err
	}
	defer sftpCli.Close()
	defer sshCli.Close()

	filesDir := path.Join(target.root, "files")
	entries, err := sftpCli.ReadDir(filesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []ObjectMetadata{}, nil
		}
		return nil, err
	}
	var out []ObjectMetadata
	for _, e := range entries {
		if e.IsDir() || validateKey(e.Name()) != nil {
			continue
		}
		meta := ObjectMetadata{
			Key:       e.Name(),
			SizeBytes: e.Size(),
			StoredAt:  e.ModTime().UTC(),
		}
		if mf, mErr := sftpCli.Open(path.Join(target.root, "metadata", "files", e.Name()+".json")); mErr == nil {
			_ = json.NewDecoder(mf).Decode(&meta)
			_ = mf.Close()
		}
		out = append(out, meta)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (c *SSHClient) PutArchive(ctx context.Context, node NodeTarget, fileID, versionID, expectedSHA256, filename string, _ int64, body io.Reader) (*ObjectMetadata, error) {
	if err := validateKey(fileID); err != nil {
		return nil, err
	}
	if err := validateKey(versionID); err != nil {
		return nil, err
	}

	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	if err != nil {
		return nil, err
	}
	defer sftpCli.Close()
	defer sshCli.Close()

	if err := ensureDirsSFTP(sftpCli, target.root); err != nil {
		return nil, err
	}

	archiveDir := path.Join(target.root, "archive", fileID)
	destPath := path.Join(archiveDir, versionID)
	metaKey := fileID + "__" + versionID
	metaPath := path.Join(target.root, "metadata", "archive", metaKey+".json")

	// Enforce archive immutability
	if _, statErr := sftpCli.Stat(destPath); statErr == nil {
		ver, _ := verifyRemoteFile(sshCli, sftpCli, fileID+"/"+versionID, destPath, "")
		if expectedSHA256 != "" && ver != nil && strings.EqualFold(ver.ActualSHA256, expectedSHA256) {
			return &ObjectMetadata{
				Key:            fileID + "/" + versionID,
				FileID:         fileID,
				VersionID:      versionID,
				Filename:       filename,
				SizeBytes:      ver.SizeBytes,
				SHA256Checksum: ver.ActualSHA256,
			}, nil
		}
		return nil, fmt.Errorf("%w: archived version already exists", ErrArchiveImmutable)
	}

	if err := sftpCli.MkdirAll(archiveDir); err != nil {
		return nil, err
	}
	size, actualSHA, err := streamAtomicSFTP(sftpCli, target.root, destPath, expectedSHA256, body)
	if err != nil {
		return nil, err
	}

	meta := &ObjectMetadata{
		Key:            fileID + "/" + versionID,
		FileID:         fileID,
		VersionID:      versionID,
		Filename:       filename,
		SizeBytes:      size,
		SHA256Checksum: actualSHA,
		StoredAt:       time.Now().UTC(),
	}
	if err := writeJSONAtomicSFTP(sftpCli, target.root, metaPath, meta); err != nil {
		return nil, err
	}

	// Best-effort human-readable archive symlink under /srv/distributed-storage/browse/archive/
	if safeName := sanitizeBrowseSegment(filename); safeName != "" {
		archBrowseDir := path.Join(target.root, "browse", "archive")
		if sftpCli.MkdirAll(archBrowseDir) == nil {
			linkPath := path.Join(archBrowseDir, safeName)
			if _, statErr := sftpCli.Lstat(linkPath); statErr == nil {
				shortVer := versionID
				if len(shortVer) > 8 {
					shortVer = shortVer[:8]
				}
				linkPath = path.Join(archBrowseDir, shortVer+"_"+safeName)
			}
			_ = sftpCli.Symlink(destPath, linkPath)
		}
	}
	return meta, nil
}

func (c *SSHClient) GetArchive(ctx context.Context, node NodeTarget, fileID, versionID string) (io.ReadCloser, int64, string, error) {
	if err := validateKey(fileID); err != nil {
		return nil, 0, "", err
	}
	if err := validateKey(versionID); err != nil {
		return nil, 0, "", err
	}
	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	if err != nil {
		return nil, 0, "", err
	}

	destPath := path.Join(target.root, "archive", fileID, versionID)
	f, err := sftpCli.Open(destPath)
	if err != nil {
		_ = sftpCli.Close()
		_ = sshCli.Close()
		if os.IsNotExist(err) {
			return nil, 0, "", ErrNotFound
		}
		return nil, 0, "", err
	}
	var size int64
	if st, sErr := f.Stat(); sErr == nil {
		size = st.Size()
	}
	return &sshReadCloser{file: f, sftpCli: sftpCli, sshCli: sshCli}, size, "", nil
}

func (c *SSHClient) VerifyArchive(ctx context.Context, node NodeTarget, fileID, versionID, expectedSHA256 string) (*VerifyResult, error) {
	if err := validateKey(fileID); err != nil {
		return nil, err
	}
	if err := validateKey(versionID); err != nil {
		return nil, err
	}
	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	if err != nil {
		return nil, err
	}
	defer sftpCli.Close()
	defer sshCli.Close()

	return verifyRemoteFile(sshCli, sftpCli, fileID+"/"+versionID, path.Join(target.root, "archive", fileID, versionID), expectedSHA256)
}

func (c *SSHClient) ListArchive(ctx context.Context, node NodeTarget) ([]ObjectMetadata, error) {
	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	if err != nil {
		return nil, err
	}
	defer sftpCli.Close()
	defer sshCli.Close()

	archRoot := path.Join(target.root, "archive")
	fileDirs, err := sftpCli.ReadDir(archRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return []ObjectMetadata{}, nil
		}
		return nil, err
	}
	var out []ObjectMetadata
	for _, fd := range fileDirs {
		if !fd.IsDir() || fd.Name() == "folders" || validateKey(fd.Name()) != nil {
			continue
		}
		vers, err := sftpCli.ReadDir(path.Join(archRoot, fd.Name()))
		if err != nil {
			continue
		}
		for _, ve := range vers {
			if ve.IsDir() || validateKey(ve.Name()) != nil {
				continue
			}
			out = append(out, ObjectMetadata{
				Key:       fd.Name() + "/" + ve.Name(),
				FileID:    fd.Name(),
				VersionID: ve.Name(),
				SizeBytes: ve.Size(),
				StoredAt:  ve.ModTime().UTC(),
			})
		}
	}
	return out, nil
}

func (c *SSHClient) PutFolder(ctx context.Context, node NodeTarget, meta FolderMetadata) (*FolderMetadata, error) {
	if err := validateKey(meta.FolderID); err != nil {
		return nil, err
	}
	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	if err != nil {
		return nil, err
	}
	defer sftpCli.Close()
	defer sshCli.Close()

	if err := ensureDirsSFTP(sftpCli, target.root); err != nil {
		return nil, err
	}

	sub := "files"
	if node.Role == "archive" {
		sub = "archive"
	}
	if err := sftpCli.MkdirAll(path.Join(target.root, sub, "folders", meta.FolderID)); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if meta.CreatedAt.IsZero() {
		meta.CreatedAt = now
	}
	meta.UpdatedAt = now
	metaPath := path.Join(target.root, "metadata", "folders", meta.FolderID+".json")
	prevMeta := readFolderMetaSFTP(sftpCli, target.root, meta.FolderID)
	if err := writeJSONAtomicSFTP(sftpCli, target.root, metaPath, &meta); err != nil {
		return nil, err
	}

	// Best-effort human-readable directory under /srv/distributed-storage/browse/<LogicalPath>
	if newBrowse, ok := browseFolderPath(target.root, meta.LogicalPath); ok {
		if prevMeta != nil && prevMeta.LogicalPath != meta.LogicalPath {
			if oldBrowse, oldOK := browseFolderPath(target.root, prevMeta.LogicalPath); oldOK && oldBrowse != newBrowse {
				_ = sftpCli.MkdirAll(path.Dir(newBrowse))
				if sftpCli.Rename(oldBrowse, newBrowse) != nil {
					_ = sftpCli.MkdirAll(newBrowse)
				}
			}
		}
		_ = sftpCli.MkdirAll(newBrowse)
	}
	return &meta, nil
}

func (c *SSHClient) DeleteFolder(ctx context.Context, node NodeTarget, folderID string) error {
	if err := validateKey(folderID); err != nil {
		return err
	}
	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	if err != nil {
		return err
	}
	defer sftpCli.Close()
	defer sshCli.Close()

	metaPath := path.Join(target.root, "metadata", "folders", folderID+".json")
	if node.Role == "archive" {
		if mf, err := sftpCli.Open(metaPath); err == nil {
			var fm FolderMetadata
			if json.NewDecoder(mf).Decode(&fm) == nil {
				_ = mf.Close()
				fm.DeletedInLive = true
				fm.UpdatedAt = time.Now().UTC()
				return writeJSONAtomicSFTP(sftpCli, target.root, metaPath, &fm)
			}
			_ = mf.Close()
		}
		return nil
	}

	if prevMeta := readFolderMetaSFTP(sftpCli, target.root, folderID); prevMeta != nil {
		if oldBrowse, ok := browseFolderPath(target.root, prevMeta.LogicalPath); ok {
			_ = sftpCli.RemoveAll(oldBrowse)
		}
	}
	_ = sftpCli.RemoveAll(path.Join(target.root, "files", "folders", folderID))
	_ = sftpCli.Remove(metaPath)
	return nil
}

func (c *SSHClient) ListFolders(ctx context.Context, node NodeTarget) ([]FolderMetadata, error) {
	sshCli, sftpCli, target, err := c.dial(ctx, node.URL)
	if err != nil {
		return nil, err
	}
	defer sftpCli.Close()
	defer sshCli.Close()

	metaDir := path.Join(target.root, "metadata", "folders")
	entries, err := sftpCli.ReadDir(metaDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []FolderMetadata{}, nil
		}
		return nil, err
	}
	var out []FolderMetadata
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if f, err := sftpCli.Open(path.Join(metaDir, e.Name())); err == nil {
			var fm FolderMetadata
			if json.NewDecoder(f).Decode(&fm) == nil {
				out = append(out, fm)
			}
			_ = f.Close()
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FolderID < out[j].FolderID })
	return out, nil
}

type sshReadCloser struct {
	file    *sftp.File
	sftpCli *sftp.Client
	sshCli  *ssh.Client
}

func (s *sshReadCloser) Read(p []byte) (int, error) {
	return s.file.Read(p)
}

func (s *sshReadCloser) Close() error {
	e1 := s.file.Close()
	e2 := s.sftpCli.Close()
	e3 := s.sshCli.Close()
	if e1 != nil {
		return e1
	}
	if e2 != nil {
		return e2
	}
	return e3
}

func randomHex() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func streamAtomicSFTP(sc *sftp.Client, root, destPath, expectedSHA256 string, body io.Reader) (int64, string, error) {
	tmpPath := path.Join(root, "temporary", "upload-"+randomHex())
	f, err := sc.Create(tmpPath)
	if err != nil {
		return 0, "", fmt.Errorf("create remote temp %s: %w", tmpPath, err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = f.Close()
			_ = sc.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	n, err := io.Copy(f, io.TeeReader(body, hasher))
	if err != nil {
		return 0, "", fmt.Errorf("stream sftp upload: %w", err)
	}
	if err := f.Close(); err != nil {
		return 0, "", err
	}

	actual := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA256 != "" && !strings.EqualFold(strings.TrimSpace(expectedSHA256), actual) {
		_ = sc.Remove(tmpPath)
		return 0, "", fmt.Errorf("%w: expected %s got %s", ErrChecksumMismatch, expectedSHA256, actual)
	}

	if err := sc.PosixRename(tmpPath, destPath); err != nil {
		_ = sc.Remove(destPath)
		if rErr := sc.Rename(tmpPath, destPath); rErr != nil {
			return 0, "", fmt.Errorf("atomic remote rename: %w", rErr)
		}
	}
	cleanup = false
	return n, actual, nil
}

func writeJSONAtomicSFTP(sc *sftp.Client, root, metaPath string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := path.Join(root, "temporary", "meta-"+randomHex())
	f, err := sc.Create(tmpPath)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, bytes.NewReader(raw)); err != nil {
		_ = f.Close()
		_ = sc.Remove(tmpPath)
		return err
	}
	if err := f.Close(); err != nil {
		_ = sc.Remove(tmpPath)
		return err
	}
	if err := sc.PosixRename(tmpPath, metaPath); err != nil {
		_ = sc.Remove(metaPath)
		return sc.Rename(tmpPath, metaPath)
	}
	return nil
}

func verifyRemoteFile(sshCli *ssh.Client, sc *sftp.Client, key, remotePath, expectedSHA string) (*VerifyResult, error) {
	st, err := sc.Stat(remotePath)
	if err != nil {
		if os.IsNotExist(err) {
			return &VerifyResult{
				Key:            key,
				Exists:         false,
				ExpectedSHA256: expectedSHA,
				Valid:          false,
			}, nil
		}
		return nil, err
	}

	var actual string
	if sess, sErr := sshCli.NewSession(); sErr == nil {
		escaped := strings.ReplaceAll(remotePath, "'", "'\\''")
		out, cmdErr := sess.Output(fmt.Sprintf("sha256sum '%s'", escaped))
		_ = sess.Close()
		if cmdErr == nil {
			fields := strings.Fields(string(out))
			if len(fields) >= 1 && len(fields[0]) == 64 {
				actual = strings.ToLower(fields[0])
			}
		}
	}

	if actual == "" {
		f, oErr := sc.Open(remotePath)
		if oErr != nil {
			return nil, oErr
		}
		h := sha256.New()
		_, _ = io.Copy(h, f)
		_ = f.Close()
		actual = hex.EncodeToString(h.Sum(nil))
	}

	valid := true
	if expectedSHA != "" {
		valid = strings.EqualFold(strings.TrimSpace(expectedSHA), actual)
	}
	return &VerifyResult{
		Key:            key,
		Exists:         true,
		SizeBytes:      st.Size(),
		ActualSHA256:   actual,
		ExpectedSHA256: expectedSHA,
		Valid:          valid,
	}, nil
}

