package web

import (
	"context"
	"database/sql"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"seshhub/internal/auth"
	"seshhub/internal/bot"
	"seshhub/internal/config"
	"seshhub/internal/forum"
	"seshhub/internal/skater"
	"seshhub/internal/twitch"
	"seshhub/internal/yt"
)

type Server struct {
	cfg    config.Config
	db     *sql.DB
	webDir string
	bot    *bot.Bot
	mux    *http.ServeMux

	tmplMu sync.Mutex
	tmpl   map[string]cachedPage
}

type cachedPage struct {
	stamp string
	t     *template.Template
}

func New(cfg config.Config, db *sql.DB, b *bot.Bot) *Server {
	yt.RefreshAccess = auth.RefreshGoogle
	s := &Server{cfg: cfg, db: db, webDir: cfg.WebDir, bot: b, mux: http.NewServeMux()}
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir(filepath.Join(cfg.WebDir, "static")))))
	s.mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(s.webDir, "static", "favicon.ico"))
	})
	s.mux.HandleFunc("GET /media/avatars/{file}", s.mediaAvatar)
	s.mux.HandleFunc("GET /media/gallery/{file}", s.mediaGallery)
	s.mux.HandleFunc("GET /media/forum/{file}", s.mediaForum)
	s.mux.HandleFunc("GET /healthz", s.healthz)
	s.mux.HandleFunc("GET /{$}", s.home)
	s.mux.HandleFunc("GET /team", s.team)
	s.mux.HandleFunc("GET /skaters", s.skatersAlias)
	s.mux.HandleFunc("GET /team/{slug}", s.skaterDetail)
	s.mux.HandleFunc("GET /friends", s.friends)
	s.mux.HandleFunc("GET /friends/{slug}", s.skaterDetail)
	s.mux.HandleFunc("GET /news", s.news)
	s.mux.HandleFunc("GET /news/{slug}", s.articleDetail)
	s.mux.HandleFunc("GET /videos", s.videos)
	s.mux.HandleFunc("GET /photos", s.photos)
	s.mux.HandleFunc("GET /episodes", s.episodes)
	s.mux.HandleFunc("GET /login", s.loginPage)
	s.mux.HandleFunc("GET /auth/discord", s.startOAuth("discord"))
	s.mux.HandleFunc("GET /auth/youtube", s.startOAuth("youtube"))
	s.mux.HandleFunc("GET /auth/discord/callback", s.callbackDiscord)
	s.mux.HandleFunc("GET /auth/youtube/callback", s.callbackYouTube)
	s.mux.HandleFunc("GET /auth/logout", s.logout)
	s.mux.HandleFunc("GET /account", s.accountPage)
	s.mux.HandleFunc("POST /account/unlink/discord", s.accountUnlink("discord"))
	s.mux.HandleFunc("POST /account/unlink/youtube", s.accountUnlink("youtube"))
	s.mux.HandleFunc("POST /account/delete", s.accountDelete)
	s.mux.HandleFunc("GET /account/export", s.accountExport)
	s.mux.HandleFunc("POST /consent", s.consent)
	s.mux.HandleFunc("POST /preview", s.preview)
	s.mux.HandleFunc("GET /access", s.accessPage)
	s.mux.HandleFunc("POST /access/request", s.accessRequest)
	s.mux.HandleFunc("POST /access/decline", s.accessDecline)
	s.mux.HandleFunc("GET /admin/access", s.adminAccess)
	s.mux.HandleFunc("POST /admin/access/{id}/approve", s.adminDecide("approved"))
	s.mux.HandleFunc("POST /admin/access/{id}/reject", s.adminDecide("rejected"))
	s.mux.HandleFunc("GET /admin/users", s.adminUsers)
	s.mux.HandleFunc("POST /admin/users/{id}/merge", s.adminUserMerge)
	s.mux.HandleFunc("POST /admin/users/{id}/unlink/discord", s.adminUserUnlink("discord"))
	s.mux.HandleFunc("POST /admin/users/{id}/unlink/youtube", s.adminUserUnlink("youtube"))
	s.mux.HandleFunc("POST /admin/users/{id}/delete", s.adminUserDelete)
	s.mux.HandleFunc("GET /admin/skaters", s.adminSkaters)
	s.mux.HandleFunc("GET /admin/skaters/{id}", s.adminSkaterEdit)
	s.mux.HandleFunc("POST /admin/skaters/{id}", s.adminSkaterEdit)
	s.mux.HandleFunc("POST /admin/skaters/{id}/delete", s.adminSkaterDelete)
	s.mux.HandleFunc("GET /dashboard/profile", s.dashboardProfile)
	s.mux.HandleFunc("POST /dashboard/profile", s.dashboardProfile)
	s.mux.HandleFunc("POST /dashboard/profile/twitch-audition", s.dashboardTwitchAudition)
	s.mux.HandleFunc("POST /dashboard/profile/filter", s.profileFilter)
	s.mux.HandleFunc("POST /dashboard/profile/clip", s.profileClip)
	s.mux.HandleFunc("GET /dashboard/gallery", s.dashboardGallery)
	s.mux.HandleFunc("POST /dashboard/gallery", s.dashboardGalleryAdd)
	s.mux.HandleFunc("POST /dashboard/gallery/order", s.dashboardGalleryOrder)
	s.mux.HandleFunc("POST /dashboard/gallery/{id}/delete", s.dashboardGalleryDelete)
	s.mux.HandleFunc("GET /admin/articles", s.adminArticles)
	s.mux.HandleFunc("GET /admin/articles/new", s.articleCreate(true))
	s.mux.HandleFunc("POST /admin/articles", s.articleCreate(true))
	s.mux.HandleFunc("GET /admin/articles/{id}", s.articleEdit(true))
	s.mux.HandleFunc("POST /admin/articles/{id}", s.articleEdit(true))
	s.mux.HandleFunc("POST /admin/articles/{id}/delete", s.articleDelete)
	s.mux.HandleFunc("GET /dashboard/articles", s.dashboardArticles)
	s.mux.HandleFunc("GET /dashboard/articles/new", s.articleCreate(false))
	s.mux.HandleFunc("POST /dashboard/articles", s.articleCreate(false))
	s.mux.HandleFunc("GET /dashboard/articles/{id}", s.articleEdit(false))
	s.mux.HandleFunc("POST /dashboard/articles/{id}", s.articleEdit(false))
	s.mux.HandleFunc("GET /forum", s.forumIndex)
	s.mux.HandleFunc("GET /forum/mentions", s.forumMentions)
	s.mux.HandleFunc("GET /forum/users", s.forumUsers)
	s.mux.HandleFunc("GET /forum/{sectionSlug}/new", s.forumNew)
	s.mux.HandleFunc("POST /forum/{sectionSlug}/new", s.forumNew)
	s.mux.HandleFunc("GET /forum/{sectionSlug}", s.forumSection)
	s.mux.HandleFunc("GET /forum/{sectionSlug}/{threadSlug}", s.forumThread)
	s.mux.HandleFunc("POST /forum/{sectionSlug}/{threadSlug}", s.forumThread)
	s.mux.HandleFunc("POST /forum/{sectionSlug}/{threadSlug}/reply", s.forumReply)
	s.mux.HandleFunc("POST /forum/{sectionSlug}/{threadSlug}/posts/{id}", s.forumPostEdit)
	s.mux.HandleFunc("POST /forum/{sectionSlug}/{threadSlug}/posts/{id}/delete", s.forumPostDelete)
	s.mux.HandleFunc("GET /admin/forum/sections", s.adminForum)
	s.mux.HandleFunc("POST /admin/forum/sections", s.adminForum)
	s.mux.HandleFunc("POST /admin/forum/sections/{id}/delete", s.adminForumDelete)
	s.mux.HandleFunc("GET /admin", s.adminHome)
	s.mux.HandleFunc("GET /admin/bot", s.adminBot)
	s.mux.HandleFunc("POST /admin/bot", s.adminBot)
	s.mux.HandleFunc("GET /admin/spot", s.adminSpot)
	s.mux.HandleFunc("POST /admin/spot", s.adminSpot)
	s.mux.HandleFunc("GET /admin/episodes", s.adminEpisodes)
	s.mux.HandleFunc("GET /admin/episodes/new", s.adminEpisodeCreate)
	s.mux.HandleFunc("POST /admin/episodes", s.adminEpisodeCreate)
	s.mux.HandleFunc("GET /admin/episodes/{n}", s.adminEpisodeEdit)
	s.mux.HandleFunc("POST /admin/episodes/{n}", s.adminEpisodeEdit)
	s.mux.HandleFunc("POST /admin/episodes/{n}/delete", s.adminEpisodeDelete)
	s.mux.HandleFunc("GET /admin/pages", s.adminPages)
	s.mux.HandleFunc("GET /admin/pages/new", s.adminPageCreate)
	s.mux.HandleFunc("POST /admin/pages", s.adminPageCreate)
	s.mux.HandleFunc("GET /admin/pages/{id}", s.adminPageEdit)
	s.mux.HandleFunc("POST /admin/pages/{id}", s.adminPageEdit)
	s.mux.HandleFunc("POST /admin/pages/{id}/delete", s.adminPageDelete)
	s.mux.HandleFunc("GET /about/privacy", s.legalPrivacy)
	s.mux.HandleFunc("GET /about/tos", s.legalTOS)
	s.mux.HandleFunc("GET /{slug...}", s.customPage)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	gw := &gzipRW{ResponseWriter: w, r: r}
	defer gw.Close()
	s.mux.ServeHTTP(gw, s.injectUser(r))
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

func serveMedia(w http.ResponseWriter, r *http.Request, path string) {
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, path)
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, page string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	u := UserFrom(r)
	data["User"] = u
	data["DiscordLogin"] = s.cfg.DiscordEnabled()
	data["YouTubeLogin"] = s.cfg.YouTubeEnabled()
	if s.cfg.GTagID != "" {
		switch consentFrom(r) {
		case "yes":
			data["GTag"] = s.cfg.GTagID
		case "":
			data["ConsentAsk"] = true
		}
	}
	authPage, _ := data["AuthPage"].(bool)
	path, _ := data["Path"].(string)
	data["NavAbout"] = path == "/about" || strings.HasPrefix(path, "/about/")
	if !authPage {
		if s.db != nil {
			if live, err := skater.ListTwitchLive(s.db); err == nil && len(live) > 0 {
				data["LiveTwitch"] = live
			}
		}
		if u != nil {
			forum.Touch(u.ID)
			data["SuperAdmin"] = auth.IsSuperAdmin(u.DiscordID, s.cfg.SuperAdminIDs)
			data["Fold"] = true
			if n, err := forum.UnreadCount(s.db, u.ID); err == nil && n > 0 {
				data["ForumUnread"] = n
			}
			if n, err := forum.UnreadMentions(s.db, u.ID); err == nil && n > 0 {
				data["MentionUnread"] = n
				if path != "/forum/mentions" {
					data["MentionBanner"] = n
				}
			}
		} else if publicHero(path) {
			data["Hero"] = true
		}
	}
	s.fillTwitchTitles(r.Context(), data)
	files := []string{
		filepath.Join(s.webDir, "templates", "layouts", "base.html"),
		filepath.Join(s.webDir, "templates", "partials", "nav.html"),
		filepath.Join(s.webDir, "templates", "partials", "signin.html"),
		filepath.Join(s.webDir, "templates", "partials", "footer.html"),
		filepath.Join(s.webDir, "templates", "partials", "consent.html"),
		filepath.Join(s.webDir, "templates", "partials", "md_editor.html"),
		filepath.Join(s.webDir, "templates", "partials", "pager.html"),
		filepath.Join(s.webDir, "templates", "partials", "forum_badge.html"),
		filepath.Join(s.webDir, "templates", "partials", "forum_md.html"),
		filepath.Join(s.webDir, "templates", "partials", "slideshow.html"),
		filepath.Join(s.webDir, "templates", "partials", "twitch_live.html"),
		filepath.Join(s.webDir, "templates", "pages", page),
	}
	t, err := s.parsed(page, files)
	if err != nil {
		slog.Error("parse templates", "err", err, "page", page)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.ExecuteTemplate(w, "base.html", data); err != nil {
		slog.Error("execute template", "err", err, "page", page)
	}
}

// fileStamp names every file. The newest modtime alone would miss a revert of an older one.
func fileStamp(files []string) (string, error) {
	var b strings.Builder
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s %d %d\n", f, info.ModTime().UnixNano(), info.Size())
	}
	return b.String(), nil
}

// parsed reuses a parse until any file's modtime or size changes.
func (s *Server) parsed(page string, files []string) (*template.Template, error) {
	stamp, err := fileStamp(files)
	if err != nil {
		return nil, err
	}
	s.tmplMu.Lock()
	if c, ok := s.tmpl[page]; ok && c.stamp == stamp {
		s.tmplMu.Unlock()
		return c.t, nil
	}
	s.tmplMu.Unlock()

	t, err := template.ParseFiles(files...)
	if err != nil {
		return nil, err
	}

	s.tmplMu.Lock()
	if s.tmpl == nil {
		s.tmpl = map[string]cachedPage{}
	}
	// A save during parse moves the stamp. Don't cache that parse under the old one.
	if now, err := fileStamp(files); err == nil && now == stamp {
		s.tmpl[page] = cachedPage{stamp: stamp, t: t}
	}
	s.tmplMu.Unlock()
	return t, nil
}

func (s *Server) fillTwitchTitles(ctx context.Context, data map[string]any) {
	if s.db == nil {
		return
	}
	live, _ := data["LiveTwitch"].([]skater.Profile)
	list, _ := data["Skaters"].([]skater.Profile)
	p, hasP := data["P"].(skater.Profile)
	need := map[string]struct{}{}
	take := func(p skater.Profile) {
		if p.TwitchLogin != "" && strings.TrimSpace(p.TwitchTitle) == "" {
			need[p.TwitchLogin] = struct{}{}
		}
	}
	for _, x := range live {
		take(x)
	}
	for _, x := range list {
		take(x)
	}
	if hasP {
		take(p)
	}
	if len(need) == 0 {
		return
	}
	logins := make([]string, 0, len(need))
	for l := range need {
		logins = append(logins, l)
	}
	titles := twitch.LastTitles(ctx, twitch.New(s.cfg.TwitchClientID, s.cfg.TwitchClientSecret), logins)
	if len(titles) == 0 {
		return
	}
	paint := func(p *skater.Profile) {
		if strings.TrimSpace(p.TwitchTitle) != "" {
			return
		}
		t := titles[p.TwitchLogin]
		if t == "" {
			return
		}
		p.TwitchTitle = t
		if p.ID != "" {
			_, _ = s.db.Exec(`UPDATE skater_profiles SET twitch_title=? WHERE id=?`, t, p.ID)
		}
	}
	for i := range live {
		paint(&live[i])
	}
	for i := range list {
		paint(&list[i])
	}
	if hasP {
		paint(&p)
		data["P"] = p
	}
	if live != nil {
		data["LiveTwitch"] = live
	}
	if list != nil {
		data["Skaters"] = list
	}
}

func publicHero(path string) bool {
	if path == "" || path == "/account" || path == "/access" || path == "/login" || path == "/forum" {
		return false
	}
	if strings.HasPrefix(path, "/admin") || strings.HasPrefix(path, "/dashboard") || strings.HasPrefix(path, "/forum/") {
		return false
	}
	return true
}

func Addr(port string) string {
	return fmt.Sprintf(":%s", port)
}

func afterSave(r *http.Request, stay, closeTo string) string {
	if r.FormValue("after") == "close" {
		return closeTo
	}
	return stay
}

func safeNext(s string) string {
	if !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.ContainsAny(s, ":\\\n\r\t ") {
		return ""
	}
	return s
}

func pageCloseTo(r *http.Request) string {
	if n := safeNext(r.FormValue("next")); n != "" {
		return n
	}
	return "/admin/pages"
}
