// saserver：石器时代 H5 重制版的游戏服务端。
//
//	运行 bin/saserver.exe，设定在 h5/config.yaml（见 config.go），没有命令行参数。
//
// 同一个端口提供：/ws（游戏连接）、/（客户端页面）、/assets/（导出的美术与音频）。
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/server"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

func residentScriptPaths() (native, compatibility string) {
	return os.Getenv("STONEAGE_AI_NATIVE_RESIDENT_SCRIPTS"), os.Getenv("STONEAGE_AI_RESIDENT_SCRIPTS")
}

func checkResidentScripts() error {
	native, compatibility := residentScriptPaths()
	path := native
	if path == "" {
		path = compatibility
	}
	if path == "" {
		return errors.New("没有配置居民脚本库")
	}
	programs, err := activities.LoadScripts(path)
	if err != nil {
		return fmt.Errorf("核对居民脚本库 %s: %w", path, err)
	}
	if len(programs) == 0 {
		return errors.New("居民脚本库为空")
	}
	routes, err := activities.NativeRoutes()
	if err != nil {
		return err
	}
	plans, err := activities.Plans()
	if err != nil {
		return err
	}
	fmt.Printf("已核对 %d 个脚本程序、%d 条原生路线和 %d 条原生任务流程。\n", len(programs), len(routes), len(plans))
	return nil
}

func loadResidentScripts(w *world.World, log *slog.Logger) {
	native, compatibility := residentScriptPaths()
	paths := []string{native}
	if compatibility != native {
		paths = append(paths, compatibility)
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		count, err := w.LoadAIResidentScripts(path)
		if err != nil {
			log.Warn("居民脚本程序加载失败", "file", path, "err", err)
			continue
		}
		log.Info("居民脚本程序已加载", "programs", count, "file", path)
		return
	}
}

func main() {
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "--check-resident-scripts":
			if err := checkResidentScripts(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "--ai-login", "--ai-models", "--ai-probe", "--ai-eval":
			if err := runAICommand(os.Args[1]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		}
	}
	level := new(slog.LevelVar)
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	enableAIPlayers := os.Getenv("STONEAGE_AI_PLAYERS") == "1"
	unifiedWorld := enableAIPlayers && os.Getenv("STONEAGE_AI_UNIFIED_WORLD") == "1"
	residentCount := world.DefaultAIResidents
	if value := strings.TrimSpace(os.Getenv("STONEAGE_AI_RESIDENTS")); enableAIPlayers && value != "" {
		var err error
		residentCount, err = strconv.Atoi(value)
		if err != nil || residentCount < 0 || residentCount > world.MaxAIResidents {
			log.Error("STONEAGE_AI_RESIDENTS 必须是有效的常驻冒险者人数", "min", 0, "max", world.MaxAIResidents)
			os.Exit(1)
		}
	}
	cfg, cfgPath, err := loadConfig()
	if err != nil {
		log.Error("读取设定失败", "file", cfgPath, "err", err)
		os.Exit(1)
	}
	for _, w := range cfg.Warnings {
		log.Warn("设定", "msg", w)
	}
	if err := level.UnmarshalText([]byte(cfg.Log)); err != nil {
		log.Error("log 要是 debug / info / warn / error", "log", cfg.Log)
		os.Exit(1)
	}
	saveLock, err := lockSave(cfg.DB)
	if err != nil {
		log.Error("无法独占游戏存档", "err", err)
		os.Exit(1)
	}
	defer saveLock.Close()

	rules, _ := cfg.Rules.world() // loadConfig 检查过了
	log.Info("设定", "file", cfgPath, "addr", cfg.Addr, "gms", cfg.GMs, "maxChars", cfg.MaxChars, "rules", fmt.Sprintf("%+v", cfg.Rules))
	start := time.Now()
	game, err := data.Load(cfg.Data)
	if err != nil {
		log.Error("读取原版数据失败", "err", err)
		os.Exit(1)
	}
	if cfg.FishingAreaData != "" {
		if err := game.ApplyFishingArea(cfg.FishingAreaData); err != nil {
			log.Error("渔村区域数据加载失败", "err", err)
			os.Exit(1)
		}
		if err := game.ApplyAngelMissionData(cfg.FishingAreaData); err != nil && !os.IsNotExist(err) {
			log.Warn("未能读取精灵召唤区域资料", "err", err)
		}
		if err := game.RestoreTearSeaFisher(cfg.FishingAreaData); err != nil && !os.IsNotExist(err) {
			log.Warn("未能恢复泪之海入口的鱼鳃草补给", "err", err)
		}
		log.Info("渔村区域数据已加载", "data", cfg.FishingAreaData)
		if restored, err := game.RestoreHighLevelLoot(cfg.FishingAreaData); err != nil {
			log.Warn("未能从参考包补回高阶掉落", "err", err)
		} else {
			log.Info("已从参考包补回高阶掉落", "entries", restored)
		}
		if restored, err := game.RestoreVerifiedCaptureAreas(cfg.FishingAreaData); err != nil {
			log.Warn("未能从参考包补回已核对捕捉点", "err", err)
		} else {
			log.Info("原生捕捉点已核对", "restored", restored)
		}
		if restored, err := game.RestoreGemTrainer(cfg.FishingAreaData); err != nil {
			log.Warn("未能从参考包补回镶宝石训练师", "err", err)
		} else {
			log.Info("镶宝石训练师已核对", "restored", restored)
		}
		if restored, err := game.RestoreSpecialTrainers(cfg.FishingAreaData); err != nil {
			log.Warn("特殊宠技训练师未补回", "err", err)
		} else {
			log.Info("特殊宠技训练师已核对", "added", restored)
		}
		if restored, err := game.RestoreQuestChainSources(cfg.FishingAreaData); err != nil {
			log.Warn("未能从参考包补回任务链来源", "err", err)
		} else {
			log.Info("已从参考包补回任务链来源", "entries", restored)
		}
	}
	if cfg.ProfessionData != "" {
		added, err := game.RestoreProfessionTeachers(cfg.ProfessionData)
		if err != nil {
			log.Error("职业参考数据加载失败", "err", err)
			os.Exit(1)
		}
		log.Info("职业参考数据已加载", "newTeachers", added, "skills", len(game.ProfessionSkills))
	}
	log.Info("练级经济掉落配置", "调整条目", game.ApplyTrainingEconomy())
	log.Info("原版数据已加载", "floors", len(game.Floors), "tileAttrs", len(game.Tiles), "warnings", len(game.Warnings), "took", time.Since(start))
	for village, id := range cfg.StarterPets {
		if id == 0 {
			continue
		}
		enemy := game.Battle.Enemies[id]
		if enemy == nil || game.Battle.Temps[enemy.TempNo] == nil {
			log.Error("出生宠物编号无效", "设定", "starterPets", "出生村序号", village+1, "敌人编号", id)
			os.Exit(1)
		}
	}

	db, err := store.OpenSQLite(cfg.DB)
	if err != nil {
		log.Error("打开数据库失败", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := world.MigrateExp(context.Background(), db, game, log); err != nil {
		log.Error("换算经验存档失败", "err", err)
		os.Exit(1)
	}
	if cfg.MigratePetTemplateSkills {
		backup := fmt.Sprintf("%s.pre-581-%s.bak", cfg.DB, time.Now().Format("20060102-150405"))
		_, err := world.MigratePetTemplateSkills(context.Background(), db, game.Battle, backup, log)
		switch {
		case errors.Is(err, world.ErrPetSkillDataMismatch):
			// 存档没动、也没写完成标记：换上正确的数据后再开机就会执行
			log.Error("拒绝给存量宠物补模板技能：数据不是 #581 修正后的版本", "err", err)
		case err != nil:
			log.Error("存量宠物补模板技能失败", "err", err)
			os.Exit(1)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	provider, err := readAIProvider()
	if err != nil {
		log.Error("AI 模型配置错误", "err", err)
		os.Exit(1)
	}
	dialogues, err := readAIDialogue(game, provider)
	if err != nil {
		log.Error("AI 对话配置错误", "err", err)
		os.Exit(1)
	}
	var actorBrain *world.AIActorBrain
	if len(dialogues) > 0 {
		if _, usesSubscription := provider.(*chatGPTDialogue); usesSubscription {
			host, _, err := net.SplitHostPort(cfg.Addr)
			if err != nil || (host != "localhost" && !net.ParseIP(host).IsLoopback()) {
				log.Error("ChatGPT 订阅模式需要仅监听本机回环地址")
				os.Exit(1)
			}
		}
		actorBrain = dialogues[0].NewActorBrain()
		actorBrain.LoadMarefiaGuide(game.PetTalk)
		actorBrain.LoadMaterialGuide(game)
		if enableAIPlayers {
			for i, key := range []string{"STONEAGE_AI_RESIDENT_GUIDE", "STONEAGE_AI_RESIDENT_SCRIPT_GUIDE"} {
				path := os.Getenv(key)
				if path == "" {
					continue
				}
				if err := actorBrain.LoadResidentGuide(path, i == 1); err != nil {
					log.Warn("居民攻略资料库加载失败", "path", path, "error", err)
				} else {
					log.Info("居民攻略资料库已加载", "path", path)
				}
			}
		}
	}

	// 每条线路一个独立的世界（原版每条线路是一台 gmsv），共用账号与角色存档
	var lines []*server.Line
	var wg sync.WaitGroup
	var families *world.Families // 家族是所有线路共用的（原版放在帐号服务器 AC）
	// 居民行为分兑换的全服每日上限（#531）由所有线路共用
	exchangeQuota := world.NewResidentExchangeQuota()
	gms := map[string]bool{}
	for _, a := range cfg.GMs {
		gms[strings.ToLower(strings.TrimSpace(a))] = true
	}
	for _, group := range cfg.Groups {
		gname := group.Name
		for _, n := range group.Lines {
			id := len(lines) + 1
			w := world.New(game, db, log.With("line", gname+n), int64(id))
			w.GMs = gms
			w.Rules = rules
			w.Name = gname + n
			w.UseAIDialogue(ctx, dialogues...)
			if os.Getenv("STONEAGE_AI_TRAIL") == "1" {
				if err := w.InstallAITrail(); err != nil {
					log.Error("巡路试行加载失败", "line", id, "err", err)
					os.Exit(1)
				}
			}
			if enableAIPlayers {
				w.RecordAIHistory = true
				load := w.LoadAIActors
				if unifiedWorld {
					load = w.LoadUnifiedAIActors
				}
				if err := load(ctx, id, residentCount); err != nil {
					log.Error("AI 玩家存档加载失败", "line", id, "err", err)
					os.Exit(1)
				}
				w.UseAIActorBrain(actorBrain)
				w.ShareResidentExchangeQuota(exchangeQuota)
				w.EnableAIResidentExpeditions()
				w.EnableResidentElimination()
				w.EnableResidentScoreV2()
				// Isolated-replay hooks (#531); never set on the live service.
				if os.Getenv("STONEAGE_AI_REPLAY_FORCE_ELIMINATION") == "1" {
					w.ForceResidentEliminationRound()
				}
				if os.Getenv("STONEAGE_AI_REPLAY_REINCARNATE_ALL") == "1" {
					w.QueueAllResidentReincarnations()
				}
				// Residents train and capture through the shared assist (#532).
				if os.Getenv("STONEAGE_AI_RESIDENT_GOAL_SEGMENTS") == "1" {
					w.EnableResidentGoalSegments()
				}
				// Residents use the assist's automatic pet swap (#623). Off
				// by default until a paired isolated replay has been read.
				if os.Getenv("STONEAGE_AI_RESIDENT_PET_SWAP") == "1" {
					w.EnableResidentPetSwap()
				}
				// Party summon tier 4 may create up to two temporary,
				// level-matched residents for a human (#495). Off by default.
				if os.Getenv("STONEAGE_AI_SUMMON_SPARRING") == "1" {
					w.EnableSummonSparring()
				}
				if os.Getenv("STONEAGE_AI_FIXED_LEVELING_CAMPAIGN") == "1" {
					w.EnableFixedResidentLevelingCampaign()
					if os.Getenv("STONEAGE_AI_MM_CAMPAIGN") == "1" {
						w.EnableMMTrainingCampaign()
						if os.Getenv("STONEAGE_AI_MM_BLESSING_RESIDUE") == "1" {
							w.EnableMMBlessingResidue()
							if os.Getenv("STONEAGE_AI_MM_TRIAL_BATCH") == "12" {
								w.EnableMMTrialBatch()
							}
						}
						if os.Getenv("STONEAGE_AI_MM_SURPLUS_CLEANUP") == "1" {
							w.EnableMMSurplusCleanup()
						}
						if os.Getenv("STONEAGE_AI_MM_REJECTED_NECKLACE_CLEANUP") == "1" {
							w.EnableMMRejectedNecklaceCleanup()
						}
					}
				}
				if value := os.Getenv("STONEAGE_AI_WAIT_CAP_MINUTES"); value != "" {
					remedy, alternative, model, err := parseResidentWaitCap(value)
					if err != nil {
						log.Error("等待上限配置无效", "value", value, "err", err)
						os.Exit(1)
					}
					w.SetResidentWaitCap(remedy, alternative, model)
				}
				// The training decision point (#523, #530 phase 5) is on by
				// default; STONEAGE_AI_DECISION_POINT=off keeps the plain ladder.
				if os.Getenv("STONEAGE_AI_DECISION_POINT") != "off" {
					w.EnableResidentDecisionPoint()
				}
				// Its careful retry of an old danger report stays off until pet
				// downs count in the retry probe (#570 replays).
				if os.Getenv("STONEAGE_AI_DANGER_RETRY") == "1" {
					w.EnableResidentDangerRetry()
				}
				// The resident work ledger (#615): off by default; shadow
				// keeps the books only, on also resumes interrupted work.
				if err := w.EnableResidentWorkLedger(os.Getenv("STONEAGE_AI_LEDGER")); err != nil {
					log.Error("居民台账开关无效", "err", err)
					os.Exit(1)
				}
				if os.Getenv("STONEAGE_AI_PERSONAL_AGENT") == "1" {
					if err := w.EnablePersonalAgents(); err != nil {
						log.Error("居民 Agent 初始化失败", "error", err)
						os.Exit(1)
					}
				}
				if os.Getenv("STONEAGE_AI_LEDGER_MODEL") == "on" {
					w.EnableResidentLedgerModel()
				}
				if path := os.Getenv("STONEAGE_AI_RESIDENT_SCRIPT_CATALOG"); path != "" {
					if entrances, err := w.LoadResidentScriptTravel(path); err != nil {
						log.Warn("旧脚本的路线入口加载失败", "err", err)
					} else {
						log.Info("旧脚本的原生入口已核对", "entrances", entrances)
					}
				}
				if os.Getenv("STONEAGE_AI_RESIDENT_BBS") == "1" {
					// Resident forum (#525); off unless explicitly enabled.
					if err := w.EnableResidentBBS(); err != nil {
						log.Error("居民论坛加载失败", "line", id, "err", err)
						os.Exit(1)
					}
				}
				if unifiedWorld {
					w.EnableResidentPacing(strings.Split(os.Getenv("STONEAGE_AI_PRIORITY_RESIDENTS"), ",")...)
				}
				log.Info("AI 玩家已加载", "line", id, "residents", residentCount)
			}

			loadResidentScripts(w, log)
			if os.Getenv("STONEAGE_AI_EXPERIENCE_SCRIPTS") == "1" {
				w.EnableExperienceScripts()
			}
			w.LoadAssistJourneys(id)

			if families == nil {
				families = w.Families()
			}
			w.ShareFamilies(families)
			lines = append(lines, &server.Line{ID: id, Group: gname, Name: n, World: w})
		}
	}
	// Restore scheduled family battles only after all candidate lines are registered.
	for _, line := range lines {
		wg.Add(1)
		go func() { defer wg.Done(); line.World.Run(ctx) }()
	}
	log.Info("线路已启动", "count", len(lines))
	if path := os.Getenv("STONEAGE_AI_WORLD_STATUS"); unifiedWorld && path != "" {
		go publishResidentWorld(ctx, path, lines, log)
	}
	worldDone := make(chan struct{})
	go func() { wg.Wait(); close(worldDone) }()

	mux := http.NewServeMux()
	registerPublicGuide(mux, game)
	// GM 账号：还没注册的名字提醒一下（注册时会保留给管理员，别人注册不走）；对外监听时再提醒一次
	for name := range gms {
		if ok, err := db.AccountExists(ctx, name); err == nil && !ok {
			log.Warn("GM 账号还没注册（别人注册不了这个名字，请尽快自己注册）", "account", name)
		}
	}
	if host, _, _ := net.SplitHostPort(cfg.Addr); host != "127.0.0.1" && host != "localhost" && host != "::1" {
		if cfg.TLSCert == "" {
			log.Warn("对外监听而且没有 TLS：账号密码会明文传输", "addr", cfg.Addr)
		}
		if len(gms) > 0 {
			log.Warn("对外监听时请确认 GM 账号用的是强密码", "gms", cfg.GMs)
		}
	}
	mux.Handle("/ws", &server.Server{Lines: lines, Store: db, Log: log, Origins: cfg.Origins, MaxChars: cfg.MaxChars, GMs: gms,
		StarterPets: cfg.StarterPets})

	mux.Handle("/assets/", cacheAtlas(os.DirFS(cfg.Assets), gzipped(http.StripPrefix("/assets/", http.FileServer(noListing{http.Dir(cfg.Assets)})))))
	// 客户端页面与脚本要求每次校验（no-cache），改完代码刷新即生效；资源文件不变，交给浏览器缓存
	clientFiles := gzipped(clientFieldCompatibility(http.FileServer(noListing{http.Dir(cfg.Client)}), os.DirFS(cfg.Client)))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		clientFiles.ServeHTTP(w, r)
	}))

	srv := &http.Server{Addr: cfg.Addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	scheme := "http"
	if cfg.TLSCert != "" {
		scheme = "https"
	}
	log.Info("服务端已启动", "url", scheme+"://"+cfg.Addr+"/")
	if cfg.TLSCert != "" {
		err = srv.ListenAndServeTLS(cfg.TLSCert, cfg.TLSKey)
	} else {
		err = srv.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {

		log.Error("监听失败", "err", err)
		os.Exit(1)
	}
	<-worldDone
	log.Info("已退出，在线角色位置已保存")
}

// noListing 是不列目录的 http.FileSystem：打开到目录时只给 index.html，没有就 404（不把源码目录列给人看）。
type noListing struct{ fs http.FileSystem }

func (n noListing) Open(name string) (http.File, error) {
	f, err := n.fs.Open(name)
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err == nil && st.IsDir() {
		idx := strings.TrimSuffix(name, "/") + "/index.html"
		if _, err := n.fs.Open(idx); err != nil {
			f.Close()
			return nil, os.ErrNotExist
		}
	}
	return f, nil
}

// parseResidentWaitCap reads STONEAGE_AI_WAIT_CAP_MINUTES: "off", or three
// increasing minute counts for remedy, alternative and model, such as
// "10,20,40". Unset keeps the built-in defaults.
func parseResidentWaitCap(value string) (remedy, alternative, model time.Duration, err error) {
	if strings.TrimSpace(value) == "off" {
		return -1, 0, 0, nil
	}
	parts := strings.Split(value, ",")
	if len(parts) != 3 {
		return 0, 0, 0, fmt.Errorf("需要三个分钟数或 off")
	}
	var minutes [3]int
	for i, part := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n <= 0 || i > 0 && n <= minutes[i-1] {
			return 0, 0, 0, fmt.Errorf("分钟数须为递增的正整数")
		}
		minutes[i] = n
	}
	return time.Duration(minutes[0]) * time.Minute, time.Duration(minutes[1]) * time.Minute,
		time.Duration(minutes[2]) * time.Minute, nil
}
