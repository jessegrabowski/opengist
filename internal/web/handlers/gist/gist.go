package gist

import (
	"bufio"
	"bytes"
	gojson "encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/thomiceli/opengist/internal/config"
	"github.com/thomiceli/opengist/internal/db"
	"github.com/thomiceli/opengist/internal/git"
	"github.com/thomiceli/opengist/internal/render"
	"github.com/thomiceli/opengist/internal/web/context"
)

func GistIndex(ctx *context.Context) error {
	if ctx.GetData("gistpage") == "js" {
		return GistJs(ctx)
	} else if ctx.GetData("gistpage") == "json" {
		return GistJson(ctx)
	}

	gist := ctx.GetData("gist").(*db.Gist)
	revision := ctx.Param("revision")

	if revision == "" {
		revision = "HEAD"
	}

	files, hasMoreFiles, err := gist.Files(revision, true)
	if _, ok := err.(*git.RevisionNotFoundError); ok {
		return ctx.NotFound("Revision not found")
	} else if err != nil {
		return ctx.ErrorRes(500, "Error fetching files", err)
	}

	renderedFiles := render.RenderFiles(files)

	if !config.C.DisableComments {
		if err := setGistPageComments(ctx, gist, revision, files); err != nil {
			return ctx.ErrorRes(500, "Error fetching comments", err)
		}
	}

	ctx.SetData("page", "code")
	ctx.SetData("commit", revision)
	ctx.SetData("files", renderedFiles)
	ctx.SetData("hasMoreFiles", hasMoreFiles)
	ctx.SetData("revision", revision)
	ctx.SetData("htmlTitle", gist.Title)
	setGistCSP(ctx)
	return ctx.Html("gist.html")
}

// setGistPageComments sets the comments placed inline at the revision, on
// lines as lineThreads and on notebook cells as cellThreads, and the last
// comments of the bottom list, as comments. The
// bottom list is measured against HEAD and leaves out what the page already
// shows inline. When the revision is a commit in HEAD's history, which can
// take line comments, it also sets its full sha as commitSha.
func setGistPageComments(ctx *context.Context, gist *db.Gist, revision string, files []*git.File) error {
	if err := setCommentableSha(ctx, gist, revision); err != nil {
		return err
	}

	viewedFiles, err := revisionFilesOf(gist, files)
	if err != nil {
		return err
	}
	bottomList := db.UnplacedComments(viewedFiles)
	if revision != "HEAD" {
		headFiles, err := revisionFiles(gist, "HEAD")
		if err != nil {
			return err
		}
		bottomList = db.UnplacedComments(headFiles, viewedFiles)
	}

	placed, err := gist.GetComments(db.PlacedComments(viewedFiles))
	if err != nil {
		return err
	}
	placedThreads, err := renderThreads(gist, placed)
	if err != nil {
		return err
	}
	lineThreads := map[string]map[int][]*render.RenderedComment{}
	cellThreads := map[string]map[string][]*render.RenderedComment{}
	for _, comment := range placedThreads {
		anchor := comment.Anchor()
		fileName := placedFileName(viewedFiles, comment.GistComment)
		if anchor.IsCell() {
			addThread(cellThreads, fileName, anchor.CellID, comment)
		} else {
			addThread(lineThreads, fileName, int(anchor.LineEnd), comment)
		}
	}
	ctx.SetData("lineThreads", lineThreads)
	ctx.SetData("cellThreads", cellThreads)

	// One more than shown, to know if there are older ones on the comments page
	comments, err := gist.GetLastComments(bottomList, lastCommentsCount+1)
	if err != nil {
		return err
	}
	if len(comments) > lastCommentsCount {
		comments = comments[1:]
		ctx.SetData("moreComments", true)
	}
	threads, err := renderThreads(gist, comments)
	if err != nil {
		return err
	}
	ctx.SetData("comments", threads)
	return nil
}

func setCommentableSha(ctx *context.Context, gist *db.Gist, revision string) error {
	commitSha, err := gist.ResolveRevision(revision)
	var notFound *git.RevisionNotFoundError
	if errors.As(err, &notFound) {
		// a tree rather than a commit
		return nil
	} else if err != nil {
		return err
	}

	inHistory, err := gist.IsInHistory(commitSha)
	if err != nil {
		return err
	}
	if inHistory {
		ctx.SetData("commitSha", commitSha)
	}
	return nil
}

// addThread adds thread to the threads of fileName at key.
func addThread[K comparable](threads map[string]map[K][]*render.RenderedComment, fileName string, key K, thread *render.RenderedComment) {
	if threads[fileName] == nil {
		threads[fileName] = map[K][]*render.RenderedComment{}
	}
	threads[fileName][key] = append(threads[fileName][key], thread)
}

// revisionFilesOf returns what the files of a revision, read as the gist page
// reads them, offer to place the gist's comments on.
func revisionFilesOf(gist *db.Gist, files []*git.File) (db.RevisionFiles, error) {
	commented, err := gist.CommentedCellIDs()
	if err != nil {
		return db.RevisionFiles{}, err
	}
	revisionFiles := db.RevisionFiles{BlobHashes: map[string]string{}, Cells: map[string]map[string]string{}}
	for _, file := range files {
		revisionFiles.BlobHashes[file.Filename] = file.Hash
		if render.IsJupyter(file.Filename) {
			revisionFiles.Cells[file.Filename] = commentedCells(file.Content, commented)
		}
	}
	return revisionFiles, nil
}

// revisionFiles returns what the files of the gist at revision offer to place
// its comments on, as revisionFilesOf.
func revisionFiles(gist *db.Gist, revision string) (db.RevisionFiles, error) {
	hashes, err := gist.BlobHashes(revision)
	if err != nil {
		return db.RevisionFiles{}, err
	}
	commented, err := gist.CommentedCellIDs()
	if err != nil {
		return db.RevisionFiles{}, err
	}
	revisionFiles := db.RevisionFiles{BlobHashes: hashes, Cells: map[string]map[string]string{}}
	for fileName := range hashes {
		if !render.IsJupyter(fileName) || len(commented) == 0 {
			continue
		}
		// read whole, as the gist page reads notebooks
		file, err := gist.File(revision, fileName, false)
		if err != nil {
			return db.RevisionFiles{}, err
		}
		if file != nil {
			revisionFiles.Cells[fileName] = commentedCells(file.Content, commented)
		}
	}
	return revisionFiles, nil
}

// commentedCells returns the hash of the source of each cell of the notebook
// content that is commented on, by cell id, which bounds them by the gist's
// comments rather than by the notebook. A cell id the notebook repeats keeps
// its first cell. A notebook that is not JSON has none.
func commentedCells(content string, commented map[string]bool) map[string]string {
	cells, _ := render.NotebookCells(content)
	sourceHashes := map[string]string{}
	for _, cell := range cells {
		if _, seen := sourceHashes[cell.ID]; commented[cell.ID] && !seen {
			sourceHashes[cell.ID] = cell.SourceHash()
		}
	}
	return sourceHashes
}

// placedFileName returns the name of the file of files that the placed comment
// is placed on. It is the comment's file name, unless the database compares
// names case-insensitively and the file was renamed only in case.
func placedFileName(files db.RevisionFiles, comment *db.GistComment) string {
	fileName := *comment.FileName
	if _, ok := files.BlobHashes[fileName]; ok {
		return fileName
	}
	for name := range files.BlobHashes {
		if !strings.EqualFold(name, fileName) {
			continue
		}
		renamed := *comment
		renamed.FileName = &name
		if renamed.IsPlacedAt(files) {
			return name
		}
	}
	return fileName
}

func GistJson(ctx *context.Context) error {
	gist := ctx.GetData("gist").(*db.Gist)
	if err := guardPrivateEmbed(ctx, gist); err != nil {
		return err
	}

	var files []*git.File
	hasMoreFiles := false
	embedFile := ctx.QueryParam("file")

	if embedFile != "" {
		file, err := gist.File("HEAD", embedFile, true)
		if err != nil {
			return ctx.ErrorRes(500, "Error fetching file", err)
		}
		if file == nil {
			return ctx.NotFound("File not found")
		}
		files = []*git.File{file}
	} else {
		var err error
		files, hasMoreFiles, err = gist.Files("HEAD", true)
		if err != nil {
			return ctx.ErrorRes(500, "Error fetching files", err)
		}
	}

	renderedFiles := render.RenderFiles(files)
	ctx.SetData("files", renderedFiles)
	ctx.SetData("hasMoreFiles", hasMoreFiles)

	topics, err := gist.GetTopics()
	if err != nil {
		return ctx.ErrorRes(500, "Error fetching topics for gist", err)
	}

	htmlbuf := bytes.Buffer{}
	w := bufio.NewWriter(&htmlbuf)
	if err = ctx.Echo().Renderer.Render(w, "gist_embed.html", ctx.DataMap(), ctx); err != nil {
		return err
	}
	_ = w.Flush()

	jsBaseUrl, err := url.JoinPath(ctx.GetData("baseHttpUrl").(string), gist.User.Username, gist.Identifier()+".js")
	if err != nil {
		return ctx.ErrorRes(500, "Error joining js url", err)
	}

	// Build per-file and per-theme URL variants.
	fileQuery, themeSep := "", "?"
	if embedFile != "" {
		fileQuery = "?file=" + url.QueryEscape(embedFile)
		themeSep = "&"
	}
	jsUrl := jsBaseUrl + fileQuery
	baseHttpUrl := ctx.GetData("baseHttpUrl").(string)
	cssUrl, err := manifestCssUrl(baseHttpUrl, "ts/embed.ts")
	if err != nil {
		return ctx.ErrorRes(500, "Missing embed CSS in manifest", err)
	}

	return ctx.JSON(200, map[string]interface{}{
		"owner":       gist.User.Username,
		"id":          gist.Identifier(),
		"uuid":        gist.Uuid,
		"title":       gist.Title,
		"description": gist.Description,
		"created_at":  time.Unix(gist.CreatedAt, 0).Format(time.RFC3339),
		"visibility":  gist.VisibilityStr(),
		"files":       renderedFiles,
		"topics":      topics,
		"embed": map[string]string{
			"html":     htmlbuf.String(),
			"css":      cssUrl,
			"js":       jsUrl,
			"js_dark":  jsUrl + themeSep + "dark",
			"js_light": jsUrl + themeSep + "light",
			"js_auto":  jsUrl + themeSep + "auto",
		},
	})
}

func GistJs(ctx *context.Context) error {
	params := ctx.QueryParams()
	_, hasDark := params["dark"]
	_, hasLight := params["light"]

	theme := "auto"
	autoMode := true
	if hasDark {
		ctx.SetData("dark", "dark")
		theme = "dark"
		autoMode = false
	} else if hasLight {
		theme = "light"
		autoMode = false
	}

	// In auto mode the card design follows the OS via a prefers-color-scheme
	// media query (see .theme-auto in embed.css), so it no longer depends on the
	// JS class-toggle alone.
	if autoMode {
		ctx.SetData("themeAuto", true)
	}

	gist := ctx.GetData("gist").(*db.Gist)
	if err := guardPrivateEmbed(ctx, gist); err != nil {
		return err
	}

	var files []*git.File
	hasMoreFiles := false
	embedFile := ctx.QueryParam("file")

	if embedFile != "" {
		file, err := gist.File("HEAD", embedFile, true)
		if err != nil {
			return ctx.ErrorRes(500, "Error fetching file", err)
		}
		if file == nil {
			return ctx.NotFound("File not found")
		}
		files = []*git.File{file}
	} else {
		var err error
		files, hasMoreFiles, err = gist.Files("HEAD", true)
		if err != nil {
			return ctx.ErrorRes(500, "Error fetching files", err)
		}
	}

	renderedFiles := render.RenderFiles(files)
	ctx.SetData("files", renderedFiles)
	ctx.SetData("hasMoreFiles", hasMoreFiles)

	htmlbuf := bytes.Buffer{}
	w := bufio.NewWriter(&htmlbuf)
	if err := ctx.Echo().Renderer.Render(w, "gist_embed.html", ctx.DataMap(), ctx); err != nil {
		return err
	}
	_ = w.Flush()

	baseHttpUrl := ctx.GetData("baseHttpUrl").(string)
	cssUrl, err := manifestCssUrl(baseHttpUrl, "ts/embed.ts")
	if err != nil {
		return ctx.ErrorRes(500, "Missing embed CSS in manifest", err)
	}

	themeUrl, err := manifestCssUrl(baseHttpUrl, "ts/"+theme+".ts")
	if err != nil {
		return ctx.ErrorRes(500, "Missing theme CSS in manifest", err)
	}

	js, err := escapeJavaScriptContent(htmlbuf.String(), cssUrl, themeUrl, autoMode)
	if err != nil {
		return ctx.ErrorRes(500, "Error escaping JavaScript content", err)
	}
	ctx.Response().Header().Set("Cache-Control", "no-store")
	ctx.Response().Header().Set("Content-Type", "text/javascript")
	return ctx.PlainText(200, js)
}

// guardPrivateEmbed keeps another origin from reading a private gist through
// its embed. Browsers send the SameSite=Lax session cookie with a script loaded
// by another origin of the same site, so the response is marked same-origin
// only and, when the owner's session grants access, such requests are refused.
// Requests without Sec-Fetch-Site (non-browser clients, or plain HTTP where
// browsers omit it) rely on the response header alone.
func guardPrivateEmbed(ctx *context.Context, gist *db.Gist) error {
	if gist.Private != db.PrivateVisibility {
		return nil
	}
	ctx.Response().Header().Set("Cross-Origin-Resource-Policy", "same-origin")

	// Without the owner's session, access was granted by an access token, which
	// browsers never attach on their own.
	if ctx.User == nil || ctx.User.ID != gist.UserID {
		return nil
	}

	switch ctx.Request().Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return nil
	}
	// Following a link from another site doesn't expose the response to it.
	if ctx.Request().Header.Get("Sec-Fetch-Dest") == "document" {
		return nil
	}
	return ctx.NotFound("Gist not found")
}

func Preview(ctx *context.Context) error {
	content := ctx.FormValue("content")

	previewStr, err := render.MarkdownString(content)
	if err != nil {
		return ctx.ErrorRes(500, "Error rendering markdown", err)
	}

	return ctx.PlainText(200, previewStr)
}

// manifestCssUrl returns the full CSS URL for a vite manifest key (e.g. "ts/embed.ts").
// In dev mode (ManifestEntries is nil) it falls back to the vite dev server, deriving the
// CSS path from the TS key: "ts/embed.ts" → "http://localhost:16157/css/embed.css".
func manifestCssUrl(baseHttpUrl, key string) (string, error) {
	if context.ManifestEntries == nil {
		name := strings.TrimSuffix(strings.TrimPrefix(key, "ts/"), ".ts")
		return "http://localhost:16157/css/" + name + ".css", nil
	}
	entry, ok := context.ManifestEntries[key]
	if !ok || len(entry.Css) == 0 {
		return "", fmt.Errorf("no CSS entry for manifest key %q", key)
	}
	return url.JoinPath(baseHttpUrl, entry.Css[0])
}

func escapeJavaScriptContent(htmlContent, cssUrl, themeUrl string, autoMode bool) (string, error) {
	jsonContent, err := gojson.Marshal(htmlContent)
	if err != nil {
		return "", fmt.Errorf("failed to encode content: %w", err)
	}

	jsonCssUrl, err := gojson.Marshal(cssUrl)
	if err != nil {
		return "", fmt.Errorf("failed to encode CSS URL: %w", err)
	}

	jsonThemeUrl, err := gojson.Marshal(themeUrl)
	if err != nil {
		return "", fmt.Errorf("failed to encode Theme URL: %w", err)
	}

	jsonAutoMode, err := gojson.Marshal(autoMode)
	if err != nil {
		return "", fmt.Errorf("failed to encode auto mode: %w", err)
	}

	js := fmt.Sprintf(`
(function() {
    if (!customElements.get('opengist-embed')) {
        customElements.define('opengist-embed', class extends HTMLElement {
            constructor() {
                super();
                this.attachShadow({ mode: 'open' });
            }

            init(css1, css2, content, autoMode) {
                this.shadowRoot.innerHTML = %s
                    <style>
                        @import url(${css1});
                        @import url(${css2});
                        :host { display: block; font-family: sans-serif; font-size: 16px; line-height: 1.5; text-align: left; }
                    </style>
                    <div class="container">${content}</div>
                %s;
                if (autoMode) {
                    const mq = window.matchMedia('(prefers-color-scheme: dark)');
                    const htmlDiv = this.shadowRoot.querySelector('.html');
                    const applyTheme = () => htmlDiv && htmlDiv.classList.toggle('dark', mq.matches);
                    mq.addEventListener('change', applyTheme);
                    applyTheme();
                }
                this.shadowRoot.querySelectorAll('.copy-embed-btn, .copy-code-btn').forEach(function(btn) {
                    btn.addEventListener('click', function() {
                        var codeBlock = btn.closest('.code-block-wrapper');
                        var block = codeBlock || btn.closest('.rounded-md');
                        var el = block && block.querySelector(codeBlock ? 'pre code' : '.gist-content');
                        if (!el) return;
                        var content = el.cloneNode(true);
                        content.querySelectorAll('.ln, .lnt').forEach(function(lineNumber) {
                            lineNumber.remove();
                        });
                        Promise.resolve().then(function() {
                            return navigator.clipboard.writeText(content.textContent || '');
                        }).then(function() {
                            btn.setAttribute('data-copied', 'true');
                            setTimeout(function() { btn.removeAttribute('data-copied'); }, 1200);
                        }).catch(function(err) {
                            console.error('Could not copy text: ', err);
                        });
                    });
                });
            }
        });
    }

    var currentScript = document.currentScript || (function() {
        var scripts = document.getElementsByTagName('script');
        return scripts[scripts.length - 1];
    })();

    const instance = document.createElement('opengist-embed');
    instance.init(%s, %s, %s, %s);
    currentScript.parentNode.insertBefore(instance, currentScript.nextSibling);
})();
`,
		"`",
		"`",
		string(jsonCssUrl),
		string(jsonThemeUrl),
		string(jsonContent),
		string(jsonAutoMode),
	)

	return js, nil
}

func setGistCSP(ctx *context.Context) {
	if os.Getenv("OG_DEV") == "1" {
		return
	}
	nonce, _ := ctx.GetData("cspNonce").(string)
	ctx.Response().Header().Set("Content-Security-Policy",
		"default-src 'self'; "+
			"script-src 'self' 'nonce-"+nonce+"'; "+
			"style-src 'self' 'unsafe-inline'; "+
			// https: (not just 'self') so remote avatars — Gravatar, GitHub/GitLab/
			// Gitea/OIDC OAuth avatars — and images embedded in rendered gist
			// markdown are allowed.
			"img-src 'self' data: https:; "+
			"font-src 'self' data:; "+
			"connect-src 'self'; "+
			// 'self' (not 'none') so same-origin PDF previews keep working via
			// the <embed> element PDFObject inserts.
			"object-src 'self'; "+
			"base-uri 'self'; "+
			"frame-ancestors 'self'")
}
