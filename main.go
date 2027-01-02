package main

import (
	"log"
	"os"
	"path/filepath"

	"publisher/internal/browser"
	"publisher/internal/cookiesync"
	"publisher/internal/platforms"
	"publisher/internal/queue"
	"publisher/internal/schedule"
	"publisher/internal/stats"
	"publisher/internal/store"
	"publisher/internal/wording"

	"github.com/egoist/mygo"
)

func main() {
	// The app lives on in the tray: launching it again shows that window
	// instead of a second app fighting over the browser profile.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Fatal(err)
	}
	s, err := store.Open(filepath.Join(dir, "data.json"))
	if err != nil {
		log.Fatal(err)
	}
	// The user's own words platforms forbid, and the built-in ones turned
	// off, for every check (wording.Check).
	if err := wording.Configure(s.Settings().Wording); err != nil {
		log.Println("wording:", err)
	}
	mygo.Bind(&Words{store: s})
	b := browser.New(filepath.Join(dir, "chrome-profile"))
	b.BeforeClose(func() { _ = platforms.KeepSessions(b) })
	accounts := &Accounts{store: s, browser: b}
	alert := &alerts{store: s}
	q := queue.New(s, b, filepath.Join(dir, "shots"), func(t store.Task) {
		TaskUpdated.Broadcast(t)
		alert.taskChanged(t)
	}, func(id string) { accounts.record(platforms.Get(id), false) })

	accounts.syncErr = cookiesync.Listen(&cookiesync.Handler{
		Platforms: platforms.SyncPlatforms,
		Import:    accounts.importCookies,
	})

	// Without a license (or the trial) the page shows the lock screen and
	// the queue, schedule and sync folders refuse to work.
	lic := newLicense(filepath.Join(dir, "license.json"))
	q.Gate(lic.allowed)
	// Each material goes out with the promo line (设置 → 引流), when on.
	q.Promo(promoLine(s))
	mygo.Bind(&Promo{store: s})
	mygo.Bind(lic)
	go lic.watch()

	library := &Library{store: s, allowed: lic.allowed}
	mygo.Bind(library)
	mygo.Bind(accounts)
	mygo.Bind(&Publisher{store: s, queue: q})
	st, err := stats.Open(filepath.Join(dir, "stats.json"))
	if err != nil {
		log.Fatal(err)
	}
	data := &Data{store: s, stats: st, browser: b, accounts: accounts}
	mygo.Bind(data)
	// A publish round takes priority over background stats reads on the shared
	// browser; once the round finishes, read stats before closing it.
	q.BeforeRun(data.yieldToTasks)
	q.AfterRun(data.afterTasks)
	go data.rematch()
	go data.watch()
	// The topic radar (选题, 周报) runs inside the app.
	rad, err := newRadar(filepath.Join(dir, "radar.json"), data, s)
	if err != nil {
		log.Fatal(err)
	}
	mygo.Bind(rad)
	campaigns, err := newActivities(filepath.Join(dir, "activities.json"), data, rad.r)
	if err != nil {
		log.Fatal(err)
	}
	mygo.Bind(campaigns)
	campaigns.watchReads()
	q.SetCampaigns(activityQueue{campaigns})
	go rad.schedule()
	go rad.serve()
	go q.PruneShots()
	q.Resume()
	settings := &Settings{store: s, dataDir: dir}
	mygo.Bind(settings)
	// The page shows the background image as bg://localhost/<name>, which
	// WebView2 serves as http://bg.localhost/<name>.
	if err := mygo.Protocol.Handle("bg", mygo.FileServer(os.DirFS(settings.backgroundsDir()))); err != nil {
		log.Println("bg:", err)
	}
	if err := mygo.Protocol.Handle("cover", serveCover(s)); err != nil {
		log.Println("cover:", err)
	}
	updates := &Updates{store: s}
	mygo.Bind(updates)
	go updates.watch()
	applyTheme(s.Settings())
	// The schedule's runs bring in the sync folders' new files first, when
	// the settings say so.
	autoSync := func() {
		if !s.Settings().AutoSync || lic.allowed() != nil {
			return
		}
		if _, err := library.sync(true); err != nil {
			log.Println("sync:", err)
		}
	}
	sched := schedule.New(s, q, autoSync, func(sc store.Schedule) { ScheduleRan.Broadcast(sc) })
	sched.Allow(lic.allowed)
	mygo.Bind(&Scheduler{store: s, sched: sched})

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           appTitle,
			Width:           1180,
			Height:          760,
			MinWidth:        900,
			MinHeight:       560,
			BackgroundColor: "light-dark(#f5f6f8, #111318)", // the page's --bg in src/style.css
			StateKey:        "main",
			URL:             "/",
			// Started with the system, the app waits in the tray.
			Hidden: mygo.App.WasOpenedAtLogin(),
		})
		applyZoom(s.Settings())
		show := func() {
			win.Show()
			if win.IsMinimized() {
				win.Restore()
			}
			win.Focus()
		}
		// Closing hides the window to the tray, so the schedule keeps
		// running, unless the settings say to quit. The tray's Quit, which
		// closes every window too, ends the app.
		quitting := false
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { quitting = true })
		win.OnClose(func(e *mygo.CloseEvent) {
			if !quitting && !s.Settings().QuitOnClose {
				e.PreventDefault()
				win.Hide()
			}
		})
		mygo.App.OnSecondInstance(func([]string, string) { show() })
		showWindow = show
		if at := s.Restored(); !at.IsZero() {
			go mygo.Dialog.Error("数据文件损坏，已从备份恢复",
				"data.json 读不了，已换成 "+at.Format("2006-01-02 15:04")+" 的备份（损坏的文件留作 data.json.corrupt）。\n\n"+
					"备份之后发布过的素材会显示成未发布，所以定时发布已关闭：请先核对素材的发布状态，再到「定时发布」里重新启用。")
		}
		alert.win.Store(win)
		win.OnFocus(alert.seen)
		mygo.App.OnNotificationClick(func(string) { show() })
		tray, err := mygo.NewTray(mygo.TrayOptions{
			ID:      "publisher",
			Icon:    trayIcon,
			ToolTip: appTitle,
			Menu: mygo.NewMenu([]*mygo.MenuItem{
				{Label: "打开 Publisher", Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
				mygo.Separator(),
				{Role: mygo.RoleQuit},
			}),
		})
		if err != nil {
			log.Println("tray:", err)
		} else {
			// Windows opens the menu on a right click only.
			tray.OnClick(show)
			alert.tray.Store(tray)
		}
	})
	err = mygo.App.Run()
	b.Close()
	if err != nil {
		log.Fatal(err)
	}
}
