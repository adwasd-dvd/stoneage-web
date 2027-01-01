// 由 server/tools/protogen 根据 proto/messages.json 生成，请勿手改。

export interface AssistPetVitals { name: string; level: number; hp: number; maxHp: number; }
export interface AssistHandoff { group: string; script: string; hint: string; }
export interface AssistProduct { id: number; name: string; }
export interface AssistScript { id: string; folder: string; title: string; category: string; purpose: string; reason: string; steps: string[]; native: boolean; confirmPet: boolean; materialIDs: number[]; materials: string[]; goldBudget: number; ticket: string; craft: string; rebirth: string; missing: string[]; contract: string; needs: string[]; consumes: string[]; produces: string[]; products?: AssistProduct[]; chain: AssistChainStep[]; gaps: AssistGap[]; fillItems: number[]; fillGold: number; fillOrder: string[]; startAnyway: boolean; progress: string; maps: string[]; earlyFieldRecoveryId?: string; }
export interface AssistGap { kind: string; name: string; need: number; have: number; remedy: string; buyable: boolean; fatal: boolean; }
export interface AssistChainStep { id: string; title: string; route: string; state: string; detail: string; }
export interface CharSummary { id: number; name: string; sprite: number; face: number; level: number; hp: number; atk: number; def: number; agi: number; charm: number; dp: number; attrs: number[]; logins: number; hometown: number; }
export interface LineInfo { id: number; name: string; online: number; }
export interface ServerGroup { name: string; lines: LineInfo[]; }
export interface ObjInfo { transport: boolean; blocksWalk: boolean; id: number; kind: string; name: string; sprite: number; x: number; y: number; dir: number; level: number; leader: boolean; battle: number; help: boolean; action: number; family: string; trade: boolean; vendor: string; mind: number; nameColor: number; }
export interface LandingView { x1: number; y1: number; x2: number; y2: number; tiles: number[]; objs: number[]; walk: string; }
export interface NpcPos { name: string; x: number; y: number; }
export interface VendorEntry { index: number; kind: number; slot: number; price: number; name: string; pile: number; image: number; level: number; sprite: number; }
export interface BattleRideState { slot: number; hp: number; fell: boolean; }
export interface BattleFighter { slot: number; name: string; sprite: number; level: number; hp: number; maxHp: number; mp: number; maxMp: number; rideName: string; rideLevel: number; rideHp: number; rideMaxHp: number; fallSprite: number; boundary: number; pet?: boolean; captureDenied: boolean; ranged: boolean; rideState?: BattleRideState; }
export interface InvItem { slot: number; guard?: string; instance?: string; id: number; name: string; image: number; memo: string; level: number; pile: number; type: number; field: number; target: number; usable: boolean; equip: number; params: string; damage: string; magic: string; magicMemo: string; magicMp: number; magicField: number; magicTarget: number; magicDead: boolean; magicFunc: string; magicOption: string; flags: number; alch: string; merged: boolean; jigsaw: string; battleRecovery: string; battleRecoveryAmount: number; fieldHPKey?: string; fieldMPKey?: string; fieldSpiritKey?: string; necklace?: number[]; necklaceId?: string; }
export interface NeedleRecoil { damage: number; petDamage: number; rideHp: number; status: number; fall: boolean; dead: boolean; fly: number; }
export interface BattleEquipment { maxMp: number; fallSprite: number; ranged: boolean; }
export interface BattleEvent { actor: number; kind: string; target: number; result: string; damage: number; hp: number; dead: boolean; ok: boolean; skill: string; status: number; guardian: number; combo: boolean; joint: number; actorHp: number; mpDamage: number; guarded: boolean; petDamage: number; rideHp: number; fall: boolean; effect: number; actorMp: number; shoot: number; fly: number; name: string; sprite: number; level: number; maxHp: number; att: string; stat: number; statVal: number; recoil?: NeedleRecoil; equipment?: BattleEquipment; rideUpdates?: BattleRideState[]; }
export interface ProfessionFieldSkill { slot: number; name: string; mp: number; }
export interface ProfessionBattleSkill { slot: number; name: string; mp: number; selfTarget?: boolean; targetMode?: number; }
export interface BattleSelfState { mp: number; professionCharging?: boolean; petForgotten?: number; }
export interface ShopItem { name: string; level: number; price: number; image: number; info: string; sealed: boolean; slot: number; pile: number; fame: number; }
export interface PetSkill { slot: number; id: number; name: string; memo: string; field: number; target: number; func: string; option: string; }
export interface PetInfo { slot: number; name: string; freeName: string; sprite: number; level: number; exp: number; nextExp: number; hp: number; maxHp: number; atk: number; def: number; agi: number; loyalty: number; attrs: number[]; trans: number; maxSkill: number; skills: PetSkill[]; state: string; canRename: boolean; rideable: boolean; items: InvItem[]; guard: boolean; ext: PetExt; rideInfo: string; fused?: boolean; egg?: PetEgg; marefia?: boolean; feedGuard?: string; rideLocked?: boolean; releaseGuard?: string; }
export interface PetEgg { feeds: number; wait: number; nutrient: number[]; }
export interface PetExt { rank: number; getLevel: number; enemyId: number; alloc: number[]; std: number[]; grow: number[]; real: number[]; init: number[]; resist: number[]; critical: number; counter: number; rare: number; vai: number; magic: number[]; }
export interface GmItem { cmd: string; name: string; group: string; args: string[]; kinds: string[]; defaults: string[]; hint: string; }
export interface GmEntry { id: number; name: string; info: string; image: number; }
export interface QuestEntry { id: number; name: string; state: string; hint: string; }
export interface AddressEntry { slot: number; used: boolean; name: string; level: number; dp: number; online: number; face: number; trans: number; guard?: string; }
export interface PetResult { slot: number; name: string; exp: number; levelUp: number; level: number; }

export interface C2SAssistConfig { t: "AssistConfig"; regularEncounters: boolean; hunt: string; healHP: number; petHP: number; keepMP: number; medicine: boolean; spirits: boolean; waterBreath: boolean; pauseEncounterHP: number; resumeEncounterHP: number; petSwap?: boolean; petSwapHP?: number; petSwapLoyalty?: number; petSwapDown?: boolean; petSwapQuality?: boolean; petSwapRide?: boolean; petSwapOrder?: number[]; separateRideHP?: boolean; rideHP?: number; limitMedicineHP?: boolean; medicineHP?: number; petMedicineHP?: number; limitedHPKey?: string; limitedMPKey?: string; fieldHPKey?: string; fieldMPKey?: string; fieldSpiritKey?: string; stwField?: boolean; stwMP?: number; recoveryPolicyId?: string; }
export interface C2SAssistPlanReq { t: "AssistPlanReq"; parts: string[]; action: string; planId: string; checkSeq: number; }
export interface C2SAssistCatalogReq { t: "AssistCatalogReq"; checkSeq: number; }
export interface C2SAssistPartyRecruit { t: "AssistPartyRecruit"; action: string; count: number; purpose: string; residentId: number; }
export interface C2SAssistHelp { t: "AssistHelp"; pauseId: string; previewId: string; }
export interface C2SAssistTaskControl { t: "AssistTaskControl"; id: string; action: string; confirmPet: boolean; confirmGold: boolean; confirmTicket: boolean; goldLimit: number; confirmCraft: boolean; confirmRebirth: string; confirmItems: number[]; fillItems: number[]; fillGold: number; startAnyway: boolean; step: number; routeHash: string; guardToken?: string; trainGoals?: number[]; trainStats?: number[]; trainSaved?: number; earlyFieldRecovery?: boolean; earlyFieldRecoveryId?: string; recoveryPolicyId?: string; }
export interface C2SSetFlags { t: "SetFlags"; flags: number; }
export interface C2SCardExchange { t: "CardExchange"; }
export interface C2SCardDelete { t: "CardDelete"; index: number; }
export interface C2SMailSend { t: "MailSend"; index: number; text: string; }
export interface C2SPetMail { t: "PetMail"; index: number; pet: number; item: number; text: string; guard?: string; }
export interface C2SFamily { t: "Family"; text: string; }
export interface C2SAction { t: "Action"; x: number; y: number; action: number; }
export interface C2SMind { t: "Mind"; icon: number; }
export interface C2STrade { t: "Trade"; cmd: string; slot: number; amount: number; }
export interface C2SParty { t: "Party"; request: number; }
export interface C2SPartyKick { t: "PartyKick"; slot: number; }
export interface C2SPartyLeader { t: "PartyLeader"; }
export interface C2SVendor { t: "Vendor"; cmd: string; title: string; kinds: number[]; slots: number[]; prices: number[]; }
export interface C2SBattleHelp { t: "BattleHelp"; on: boolean; }
export interface C2SStopStayEncounter { t: "StopStayEncounter"; }
export interface C2SBattleDone { t: "BattleDone"; seq: number; }
export interface C2SBattleDoneSupport { t: "BattleDoneSupport"; }
export interface C2SJoinBattle { t: "JoinBattle"; }
export interface C2SDuel { t: "Duel"; }
export interface C2SRegister { t: "Register"; account: string; password: string; secret: string; }
export interface C2SResetPassword { t: "ResetPassword"; account: string; secret: string; password: string; }
export interface C2SAccountInfoReq { t: "AccountInfoReq"; }
export interface C2SChangePassword { t: "ChangePassword"; old: string; password: string; }
export interface C2SChangeSecret { t: "ChangeSecret"; password: string; secret: string; }
export interface C2SLogin { t: "Login"; account: string; password: string; }
export interface C2SSelectLine { t: "SelectLine"; id: number; }
export interface C2SCharList { t: "CharList"; }
export interface C2SCharCreate { t: "CharCreate"; name: string; sprite: number; face: number; vital: number; str: number; tgh: number; dex: number; earth: number; water: number; fire: number; wind: number; hometown: number; }
export interface C2SCharDelete { t: "CharDelete"; id: number; }
export interface C2SCharEnter { t: "CharEnter"; id: number; }
export interface C2SMapReq { t: "MapReq"; floor: number; x1: number; y1: number; x2: number; y2: number; }
export interface C2SNpcListReq { t: "NpcListReq"; floor: number; }
export interface C2SMove { t: "Move"; x: number; y: number; dir: number; moveEpoch?: number; }
export interface C2STurn { t: "Turn"; dir: number; }
export interface C2STalk { t: "Talk"; id: number; text?: string; }
export interface C2SChat { t: "Chat"; channel: string; text: string; color: number; area: number; }
export interface C2SReturnHome { t: "ReturnHome"; }
export interface C2SBattleCommand { t: "BattleCommand"; kind: string; target: number; item: number; timedGuard?: string; doseGuard?: string; swapGuard?: string; stwCapture?: boolean; }
export interface C2SBattlePetCommand { t: "BattlePetCommand"; skill: number; target: number; }
export interface C2SPetState { t: "PetState"; slot: number; state: string; }
export interface C2SPetRename { t: "PetRename"; slot: number; name: string; }
export interface C2SPetDrop { t: "PetDrop"; slot: number; guard?: string; }
export interface C2SPetRide { t: "PetRide"; slot: number; }
export interface C2SRideQuery { t: "RideQuery"; }
export interface C2SItemMove { t: "ItemMove"; from: number; to: number; guard?: string; }
export interface C2SPetItemEquip { t: "PetItemEquip"; pet: number; from: number; to: number; }
export interface C2SPetSkillUse { t: "PetSkillUse"; pet: number; skill: number; data: string; }
export interface C2SItemUse { t: "ItemUse"; slot: number; target: number; guard?: string; }
export interface C2SProfessionFieldUse { t: "ProfessionFieldUse"; slot: number; }
export interface C2SMagicUse { t: "MagicUse"; slot: number; target: number; }
export interface C2SItemDrop { t: "ItemDrop"; slot: number; guard?: string; expected?: number; }
export interface C2SGoldDrop { t: "GoldDrop"; amount: number; }
export interface C2SPickUp { t: "PickUp"; dir: number; }
export interface C2SStatUp { t: "StatUp"; stat: number; }
export interface C2SNpcWindowReply { t: "NpcWindowReply"; id: number; seq: number; button: number; data: string; }
export interface C2SPing { t: "Ping"; seq: number; }
export interface C2SGmCommand { t: "GmCommand"; text: string; }
export interface C2SGmListReq { t: "GmListReq"; kind: string; }
export interface C2SQuestReq { t: "QuestReq"; }
export interface C2SGmDetailReq { t: "GmDetailReq"; kind: string; id: number; }
export interface C2SLogout { t: "Logout"; }
export type C2S = C2SAssistConfig | C2SAssistPlanReq | C2SAssistCatalogReq | C2SAssistPartyRecruit | C2SAssistHelp | C2SAssistTaskControl | C2SSetFlags | C2SCardExchange | C2SCardDelete | C2SMailSend | C2SPetMail | C2SFamily | C2SAction | C2SMind | C2STrade | C2SParty | C2SPartyKick | C2SPartyLeader | C2SVendor | C2SBattleHelp | C2SStopStayEncounter | C2SBattleDone | C2SBattleDoneSupport | C2SJoinBattle | C2SDuel | C2SRegister | C2SResetPassword | C2SAccountInfoReq | C2SChangePassword | C2SChangeSecret | C2SLogin | C2SSelectLine | C2SCharList | C2SCharCreate | C2SCharDelete | C2SCharEnter | C2SMapReq | C2SNpcListReq | C2SMove | C2STurn | C2STalk | C2SChat | C2SReturnHome | C2SBattleCommand | C2SBattlePetCommand | C2SPetState | C2SPetRename | C2SPetDrop | C2SPetRide | C2SRideQuery | C2SItemMove | C2SPetItemEquip | C2SPetSkillUse | C2SItemUse | C2SProfessionFieldUse | C2SMagicUse | C2SItemDrop | C2SGoldDrop | C2SPickUp | C2SStatUp | C2SNpcWindowReply | C2SPing | C2SGmCommand | C2SGmListReq | C2SQuestReq | C2SGmDetailReq | C2SLogout;
export type C2SType = C2S["t"];

export interface S2CAssistConfigApplied { t: "AssistConfigApplied"; recoveryPolicyId: string; applied: boolean; reason: string; }
export interface S2CAssistPlanResult { t: "AssistPlanResult"; parts: string[]; preview: AssistScript; gap: string; started: boolean; checkSeq: number; }
export interface S2CAssistCatalog { t: "AssistCatalog"; scripts: AssistScript[]; handoffs: AssistHandoff[]; checkSeq: number; }
export interface S2CAssistHelpStatus { t: "AssistHelpStatus"; pauseId: string; state: string; detail: string; previewId: string; }
export interface S2CAssistTaskStatus { t: "AssistTaskStatus"; protectPoint: boolean; helpId: string; id: string; title: string; state: string; detail: string; ticket: string; pauseKind: string; resume: string; gaps: AssistGap[]; fillItems: number[]; fillGold: number; fillOrder: string[]; step: number; route: boolean; routeHash: string; guardToken?: string; }
export interface S2CAssistHuntState { t: "AssistHuntState"; reason: string; }
export interface S2CAssistEncounterRecovery { t: "AssistEncounterRecovery"; paused: boolean; reason: string; }
export interface S2CAssistPartyRecruitStatus { t: "AssistPartyRecruitStatus"; state: string; purpose: string; requested: number; coming: number; joined: number; detail: string; aidResidentId: number; tier: number; levelMin: number; levelMax: number; woken: number; sparring: number; }
export interface S2CFlags { t: "Flags"; flags: number; }
export interface S2CGmMenu { t: "GmMenu"; items: GmItem[]; }
export interface S2CGmList { t: "GmList"; kind: string; entries: GmEntry[]; }
export interface S2CQuestLog { t: "QuestLog"; quests: QuestEntry[]; available: QuestEntry[]; }
export interface S2CGmDetail { t: "GmDetail"; kind: string; id: number; image: number; lines: string[]; }
export interface S2CDuelResult { t: "DuelResult"; delta: number; dp: number; }
export interface S2CFamilyMsg { t: "FamilyMsg"; text: string; }
export interface S2CFamilyStatus { t: "FamilyStatus"; index: number; name: string; duty: number; channel: number; sprite: number; }
export interface S2CObjFamily { t: "ObjFamily"; id: number; family: string; }
export interface S2CAddressBook { t: "AddressBook"; entries: AddressEntry[]; }
export interface S2CAddressUpdate { t: "AddressUpdate"; entries: AddressEntry[]; }
export interface S2CMailRecv { t: "MailRecv"; index: number; date: string; text: string; petSprite: number; petLevel: number; petName: string; itemImage: number; }
export interface S2CObjAction { t: "ObjAction"; id: number; action: number; }
export interface S2CObjMind { t: "ObjMind"; id: number; icon: number; }
export interface S2CTradeOpen { t: "TradeOpen"; id: number; name: string; }
export interface S2CTradeItem { t: "TradeItem"; slot: number; count: number; items: InvItem[]; }
export interface S2CTradeGold { t: "TradeGold"; amount: number; }
export interface S2CTradePet { t: "TradePet"; pets: PetInfo[]; }
export interface S2CTradeState { t: "TradeState"; state: string; }
export interface S2CTradeClose { t: "TradeClose"; }
export interface S2CPartyResult { t: "PartyResult"; request: number; ok: boolean; }
export interface S2CPartyMember { t: "PartyMember"; slot: number; used: boolean; id: number; level: number; maxHp: number; hp: number; mp: number; name: string; maxMp?: number; battlePet?: AssistPetVitals; mount?: AssistPetVitals; }
export interface S2CObjMark { t: "ObjMark"; id: number; leader: boolean; battle: number; help: boolean; trade: boolean; vendor: string; }
export interface S2CVendorSetup { t: "VendorSetup"; entries: VendorEntry[]; }
export interface S2CVendorList { t: "VendorList"; seller: string; title: string; entries: VendorEntry[]; }
export interface S2CVendorClose { t: "VendorClose"; }
export interface S2CVendorDetail { t: "VendorDetail"; index: number; kind: number; item: InvItem; pet: PetInfo; }
export interface S2CSound { t: "Sound"; x: number; y: number; se: number; }
export interface S2CMapEffect { t: "MapEffect"; floor: number; effect: number; animation: number; }
export interface S2CHelpFlag { t: "HelpFlag"; on: boolean; }
export interface S2CBattleJoin { t: "BattleJoin"; fighters: BattleFighter[]; }
export interface S2CHello { t: "Hello"; version: string; serverTime: number; }
export interface S2CPetSkillResult { t: "PetSkillResult"; ok: boolean; pet: number; skill: number; }
export interface S2CError { t: "Error"; code: string; message: string; }
export interface S2CAuthResult { t: "AuthResult"; ok: boolean; message: string; }
export interface S2CAccountInfo { t: "AccountInfo"; account: string; created: string; chars: number; hasSecret: boolean; }
export interface S2CAccountResult { t: "AccountResult"; ok: boolean; message: string; }
export interface S2CServerList { t: "ServerList"; groups: ServerGroup[]; }
export interface S2CLineSelected { t: "LineSelected"; id: number; name: string; }
export interface S2CCharListResult { t: "CharListResult"; chars: CharSummary[]; maxChars: number; }
export interface S2CCharCreateResult { t: "CharCreateResult"; ok: boolean; message: string; id: number; }
export interface S2CSelf { t: "Self"; id: number; name: string; sprite: number; }
export interface S2CStatus { t: "Status"; name: string; face: number; level: number; exp: number; nextExp: number; hp: number; maxHp: number; mp: number; maxMp: number; atk: number; def: number; agi: number; charm: number; dp: number; vital: number; str: number; tgh: number; dex: number; attrs: number[]; hometown: number; trans: number; nameColor: number; points: number; detail: string[]; professionFieldSkills?: ProfessionFieldSkill[]; materialExp?: number[]; }
export interface S2CEnterFloor { t: "EnterFloor"; floor: number; name: string; palette: number; width: number; height: number; x: number; y: number; dir: number; step: number; mapVer: string; landing?: LandingView; moveEpoch?: number; }
export interface S2CMapData { t: "MapData"; floor: number; x1: number; y1: number; x2: number; y2: number; tiles: number[]; objs: number[]; walk: string; ver: string; }
export interface S2CNpcList { t: "NpcList"; floor: number; npcs: NpcPos[]; }
export interface S2CPosCorrect { t: "PosCorrect"; x: number; y: number; dir: number; }
export interface S2CObjAppear { t: "ObjAppear"; objs: ObjInfo[]; }
export interface S2CObjDisappear { t: "ObjDisappear"; ids: number[]; }
export interface S2CObjMove { t: "ObjMove"; id: number; x: number; y: number; dir: number; }
export interface S2CObjTurn { t: "ObjTurn"; id: number; dir: number; }
export interface S2CObjSprite { t: "ObjSprite"; id: number; sprite: number; }
export interface S2CNpcTalk { t: "NpcTalk"; id: number; name: string; text: string; window: boolean; }
export interface S2CNpcWindow { t: "NpcWindow"; id: number; kind: string; buttons: number; seq: number; text: string; cancelOnClose?: boolean; }
export interface S2CShopWindow { t: "ShopWindow"; id: number; seq: number; mode: string; title: string; msg: string; main: string; what: string; level: string; realy: string; full: string; stone: string; sellOnly: boolean; maxGold: number; fame: number; rest: number; items: ShopItem[]; cancelOnClose?: boolean; }
export interface S2CChatMsg { t: "ChatMsg"; channel: string; fromId: number; from: string; text: string; color: number; }
export interface S2CPong { t: "Pong"; seq: number; serverTime: number; }
export interface S2CStayEncounterState { t: "StayEncounterState"; active: boolean; }
export interface S2CBattleStart { t: "BattleStart"; field: number; mySlot: number; turnTime: number; surprise: number; fighters: BattleFighter[]; pvp: boolean; event: boolean; watch: boolean; speed: number; battleMode: number; professionSkills?: ProfessionBattleSkill[]; wild: boolean; assistEscape: boolean; assistTraining: boolean; assistCapture: string; stayEncounter?: boolean; assistTravel?: boolean; noEscape?: boolean; assistGuard?: boolean; timedExpGuard?: string; timedWaterGuard?: string; assistSwap?: boolean; }
export interface S2CBattleTurn { t: "BattleTurn"; turn: number; events: BattleEvent[]; self?: BattleSelfState; }
export interface S2CBattleEnd { t: "BattleEnd"; result: string; exp: number; levelUp: number; level: number; items: string[]; pets: PetResult[]; seq: number; }
export interface S2CPets { t: "Pets"; battle: number; ride: number; pets: PetInfo[]; }
export interface S2CInventory { t: "Inventory"; gold: number; items: InvItem[]; dropCounts?: number[]; }
export type S2C = S2CAssistConfigApplied | S2CAssistPlanResult | S2CAssistCatalog | S2CAssistHelpStatus | S2CAssistTaskStatus | S2CAssistHuntState | S2CAssistEncounterRecovery | S2CAssistPartyRecruitStatus | S2CFlags | S2CGmMenu | S2CGmList | S2CQuestLog | S2CGmDetail | S2CDuelResult | S2CFamilyMsg | S2CFamilyStatus | S2CObjFamily | S2CAddressBook | S2CAddressUpdate | S2CMailRecv | S2CObjAction | S2CObjMind | S2CTradeOpen | S2CTradeItem | S2CTradeGold | S2CTradePet | S2CTradeState | S2CTradeClose | S2CPartyResult | S2CPartyMember | S2CObjMark | S2CVendorSetup | S2CVendorList | S2CVendorClose | S2CVendorDetail | S2CSound | S2CMapEffect | S2CHelpFlag | S2CBattleJoin | S2CHello | S2CPetSkillResult | S2CError | S2CAuthResult | S2CAccountInfo | S2CAccountResult | S2CServerList | S2CLineSelected | S2CCharListResult | S2CCharCreateResult | S2CSelf | S2CStatus | S2CEnterFloor | S2CMapData | S2CNpcList | S2CPosCorrect | S2CObjAppear | S2CObjDisappear | S2CObjMove | S2CObjTurn | S2CObjSprite | S2CNpcTalk | S2CNpcWindow | S2CShopWindow | S2CChatMsg | S2CPong | S2CStayEncounterState | S2CBattleStart | S2CBattleTurn | S2CBattleEnd | S2CPets | S2CInventory;
export type S2CType = S2C["t"];

// 栏位的预设值表（fillDefaults 用）：i 数字、s 字串、b 布林、a 阵列、T:型别、A:型别阵列
const SCHEMA: Record<string, [string, string][]> = {
  AssistPetVitals: [["name","s"],["level","i"],["hp","i"],["maxHp","i"]],
  AssistHandoff: [["group","s"],["script","s"],["hint","s"]],
  AssistProduct: [["id","i"],["name","s"]],
  AssistScript: [["id","s"],["folder","s"],["title","s"],["category","s"],["purpose","s"],["reason","s"],["steps","a"],["native","b"],["confirmPet","b"],["materialIDs","a"],["materials","a"],["goldBudget","i"],["ticket","s"],["craft","s"],["rebirth","s"],["missing","a"],["contract","s"],["needs","a"],["consumes","a"],["produces","a"],["chain","A:AssistChainStep"],["gaps","A:AssistGap"],["fillItems","a"],["fillGold","i"],["fillOrder","a"],["startAnyway","b"],["progress","s"],["maps","a"]],
  AssistGap: [["kind","s"],["name","s"],["need","i"],["have","i"],["remedy","s"],["buyable","b"],["fatal","b"]],
  AssistChainStep: [["id","s"],["title","s"],["route","s"],["state","s"],["detail","s"]],
  CharSummary: [["id","i"],["name","s"],["sprite","i"],["face","i"],["level","i"],["hp","i"],["atk","i"],["def","i"],["agi","i"],["charm","i"],["dp","i"],["attrs","a"],["logins","i"],["hometown","i"]],
  LineInfo: [["id","i"],["name","s"],["online","i"]],
  ServerGroup: [["name","s"],["lines","A:LineInfo"]],
  ObjInfo: [["transport","b"],["blocksWalk","b"],["id","i"],["kind","s"],["name","s"],["sprite","i"],["x","i"],["y","i"],["dir","i"],["level","i"],["leader","b"],["battle","i"],["help","b"],["action","i"],["family","s"],["trade","b"],["vendor","s"],["mind","i"],["nameColor","i"]],
  LandingView: [["x1","i"],["y1","i"],["x2","i"],["y2","i"],["tiles","a"],["objs","a"],["walk","s"]],
  NpcPos: [["name","s"],["x","i"],["y","i"]],
  VendorEntry: [["index","i"],["kind","i"],["slot","i"],["price","i"],["name","s"],["pile","i"],["image","i"],["level","i"],["sprite","i"]],
  BattleRideState: [["slot","i"],["hp","i"],["fell","b"]],
  BattleFighter: [["slot","i"],["name","s"],["sprite","i"],["level","i"],["hp","i"],["maxHp","i"],["mp","i"],["maxMp","i"],["rideName","s"],["rideLevel","i"],["rideHp","i"],["rideMaxHp","i"],["fallSprite","i"],["boundary","i"],["captureDenied","b"],["ranged","b"]],
  InvItem: [["slot","i"],["id","i"],["name","s"],["image","i"],["memo","s"],["level","i"],["pile","i"],["type","i"],["field","i"],["target","i"],["usable","b"],["equip","i"],["params","s"],["damage","s"],["magic","s"],["magicMemo","s"],["magicMp","i"],["magicField","i"],["magicTarget","i"],["magicDead","b"],["magicFunc","s"],["magicOption","s"],["flags","i"],["alch","s"],["merged","b"],["jigsaw","s"],["battleRecovery","s"],["battleRecoveryAmount","i"]],
  NeedleRecoil: [["damage","i"],["petDamage","i"],["rideHp","i"],["status","i"],["fall","b"],["dead","b"],["fly","i"]],
  BattleEquipment: [["maxMp","i"],["fallSprite","i"],["ranged","b"]],
  BattleEvent: [["actor","i"],["kind","s"],["target","i"],["result","s"],["damage","i"],["hp","i"],["dead","b"],["ok","b"],["skill","s"],["status","i"],["guardian","i"],["combo","b"],["joint","i"],["actorHp","i"],["mpDamage","i"],["guarded","b"],["petDamage","i"],["rideHp","i"],["fall","b"],["effect","i"],["actorMp","i"],["shoot","i"],["fly","i"],["name","s"],["sprite","i"],["level","i"],["maxHp","i"],["att","s"],["stat","i"],["statVal","i"]],
  ProfessionFieldSkill: [["slot","i"],["name","s"],["mp","i"]],
  ProfessionBattleSkill: [["slot","i"],["name","s"],["mp","i"]],
  BattleSelfState: [["mp","i"]],
  ShopItem: [["name","s"],["level","i"],["price","i"],["image","i"],["info","s"],["sealed","b"],["slot","i"],["pile","i"],["fame","i"]],
  PetSkill: [["slot","i"],["id","i"],["name","s"],["memo","s"],["field","i"],["target","i"],["func","s"],["option","s"]],
  PetInfo: [["slot","i"],["name","s"],["freeName","s"],["sprite","i"],["level","i"],["exp","i"],["nextExp","i"],["hp","i"],["maxHp","i"],["atk","i"],["def","i"],["agi","i"],["loyalty","i"],["attrs","a"],["trans","i"],["maxSkill","i"],["skills","A:PetSkill"],["state","s"],["canRename","b"],["rideable","b"],["items","A:InvItem"],["guard","b"],["ext","T:PetExt"],["rideInfo","s"]],
  PetEgg: [["feeds","i"],["wait","i"],["nutrient","a"]],
  PetExt: [["rank","i"],["getLevel","i"],["enemyId","i"],["alloc","a"],["std","a"],["grow","a"],["real","a"],["init","a"],["resist","a"],["critical","i"],["counter","i"],["rare","i"],["vai","i"],["magic","a"]],
  GmItem: [["cmd","s"],["name","s"],["group","s"],["args","a"],["kinds","a"],["defaults","a"],["hint","s"]],
  GmEntry: [["id","i"],["name","s"],["info","s"],["image","i"]],
  QuestEntry: [["id","i"],["name","s"],["state","s"],["hint","s"]],
  AddressEntry: [["slot","i"],["used","b"],["name","s"],["level","i"],["dp","i"],["online","i"],["face","i"],["trans","i"]],
  PetResult: [["slot","i"],["name","s"],["exp","i"],["levelUp","i"],["level","i"]],
  AssistConfigApplied: [["recoveryPolicyId","s"],["applied","b"],["reason","s"]],
  AssistPlanResult: [["parts","a"],["preview","T:AssistScript"],["gap","s"],["started","b"],["checkSeq","i"]],
  AssistCatalog: [["scripts","A:AssistScript"],["handoffs","A:AssistHandoff"],["checkSeq","i"]],
  AssistHelpStatus: [["pauseId","s"],["state","s"],["detail","s"],["previewId","s"]],
  AssistTaskStatus: [["protectPoint","b"],["helpId","s"],["id","s"],["title","s"],["state","s"],["detail","s"],["ticket","s"],["pauseKind","s"],["resume","s"],["gaps","A:AssistGap"],["fillItems","a"],["fillGold","i"],["fillOrder","a"],["step","i"],["route","b"],["routeHash","s"]],
  AssistHuntState: [["reason","s"]],
  AssistEncounterRecovery: [["paused","b"],["reason","s"]],
  AssistPartyRecruitStatus: [["state","s"],["purpose","s"],["requested","i"],["coming","i"],["joined","i"],["detail","s"],["aidResidentId","i"],["tier","i"],["levelMin","i"],["levelMax","i"],["woken","i"],["sparring","i"]],
  Flags: [["flags","i"]],
  GmMenu: [["items","A:GmItem"]],
  GmList: [["kind","s"],["entries","A:GmEntry"]],
  QuestLog: [["quests","A:QuestEntry"],["available","A:QuestEntry"]],
  GmDetail: [["kind","s"],["id","i"],["image","i"],["lines","a"]],
  DuelResult: [["delta","i"],["dp","i"]],
  FamilyMsg: [["text","s"]],
  FamilyStatus: [["index","i"],["name","s"],["duty","i"],["channel","i"],["sprite","i"]],
  ObjFamily: [["id","i"],["family","s"]],
  AddressBook: [["entries","A:AddressEntry"]],
  AddressUpdate: [["entries","A:AddressEntry"]],
  MailRecv: [["index","i"],["date","s"],["text","s"],["petSprite","i"],["petLevel","i"],["petName","s"],["itemImage","i"]],
  ObjAction: [["id","i"],["action","i"]],
  ObjMind: [["id","i"],["icon","i"]],
  TradeOpen: [["id","i"],["name","s"]],
  TradeItem: [["slot","i"],["count","i"],["items","A:InvItem"]],
  TradeGold: [["amount","i"]],
  TradePet: [["pets","A:PetInfo"]],
  TradeState: [["state","s"]],
  TradeClose: [],
  PartyResult: [["request","i"],["ok","b"]],
  PartyMember: [["slot","i"],["used","b"],["id","i"],["level","i"],["maxHp","i"],["hp","i"],["mp","i"],["name","s"]],
  ObjMark: [["id","i"],["leader","b"],["battle","i"],["help","b"],["trade","b"],["vendor","s"]],
  VendorSetup: [["entries","A:VendorEntry"]],
  VendorList: [["seller","s"],["title","s"],["entries","A:VendorEntry"]],
  VendorClose: [],
  VendorDetail: [["index","i"],["kind","i"],["item","T:InvItem"],["pet","T:PetInfo"]],
  Sound: [["x","i"],["y","i"],["se","i"]],
  MapEffect: [["floor","i"],["effect","i"],["animation","i"]],
  HelpFlag: [["on","b"]],
  BattleJoin: [["fighters","A:BattleFighter"]],
  Hello: [["version","s"],["serverTime","i"]],
  PetSkillResult: [["ok","b"],["pet","i"],["skill","i"]],
  Error: [["code","s"],["message","s"]],
  AuthResult: [["ok","b"],["message","s"]],
  AccountInfo: [["account","s"],["created","s"],["chars","i"],["hasSecret","b"]],
  AccountResult: [["ok","b"],["message","s"]],
  ServerList: [["groups","A:ServerGroup"]],
  LineSelected: [["id","i"],["name","s"]],
  CharListResult: [["chars","A:CharSummary"],["maxChars","i"]],
  CharCreateResult: [["ok","b"],["message","s"],["id","i"]],
  Self: [["id","i"],["name","s"],["sprite","i"]],
  Status: [["name","s"],["face","i"],["level","i"],["exp","i"],["nextExp","i"],["hp","i"],["maxHp","i"],["mp","i"],["maxMp","i"],["atk","i"],["def","i"],["agi","i"],["charm","i"],["dp","i"],["vital","i"],["str","i"],["tgh","i"],["dex","i"],["attrs","a"],["hometown","i"],["trans","i"],["nameColor","i"],["points","i"],["detail","a"]],
  EnterFloor: [["floor","i"],["name","s"],["palette","i"],["width","i"],["height","i"],["x","i"],["y","i"],["dir","i"],["step","i"],["mapVer","s"]],
  MapData: [["floor","i"],["x1","i"],["y1","i"],["x2","i"],["y2","i"],["tiles","a"],["objs","a"],["walk","s"],["ver","s"]],
  NpcList: [["floor","i"],["npcs","A:NpcPos"]],
  PosCorrect: [["x","i"],["y","i"],["dir","i"]],
  ObjAppear: [["objs","A:ObjInfo"]],
  ObjDisappear: [["ids","a"]],
  ObjMove: [["id","i"],["x","i"],["y","i"],["dir","i"]],
  ObjTurn: [["id","i"],["dir","i"]],
  ObjSprite: [["id","i"],["sprite","i"]],
  NpcTalk: [["id","i"],["name","s"],["text","s"],["window","b"]],
  NpcWindow: [["id","i"],["kind","s"],["buttons","i"],["seq","i"],["text","s"]],
  ShopWindow: [["id","i"],["seq","i"],["mode","s"],["title","s"],["msg","s"],["main","s"],["what","s"],["level","s"],["realy","s"],["full","s"],["stone","s"],["sellOnly","b"],["maxGold","i"],["fame","i"],["rest","i"],["items","A:ShopItem"]],
  ChatMsg: [["channel","s"],["fromId","i"],["from","s"],["text","s"],["color","i"]],
  Pong: [["seq","i"],["serverTime","i"]],
  StayEncounterState: [["active","b"]],
  BattleStart: [["field","i"],["mySlot","i"],["turnTime","i"],["surprise","i"],["fighters","A:BattleFighter"],["pvp","b"],["event","b"],["watch","b"],["speed","i"],["battleMode","i"],["wild","b"],["assistEscape","b"],["assistTraining","b"],["assistCapture","s"]],
  BattleTurn: [["turn","i"],["events","A:BattleEvent"]],
  BattleEnd: [["result","s"],["exp","i"],["levelUp","i"],["level","i"],["items","a"],["pets","A:PetResult"],["seq","i"]],
  Pets: [["battle","i"],["ride","i"],["pets","A:PetInfo"]],
  Inventory: [["gold","i"],["items","A:InvItem"]],
};

/** 把服务端省略的零值补回去（就地修改，回传同一个物件）：收到的消息每个栏位都在，和服务端没省略时一样 */
export function fillDefaults<T>(o: T, type?: string): T {
  const s = SCHEMA[type ?? (o as { t: string }).t];
  if (!s || !o || typeof o !== "object") return o;
  const r = o as Record<string, unknown>;
  for (const [k, kind] of s) {
    const v = r[k];
    switch (kind) {
      case "i": if (v === undefined) r[k] = 0; break;
      case "s": if (v === undefined) r[k] = ""; break;
      case "b": if (v === undefined) r[k] = false; break;
      case "a": if (v === undefined || v === null) r[k] = []; break;
      default:
        if (kind.startsWith("A:")) { if (v === undefined || v === null) r[k] = []; else for (const x of v as unknown[]) fillDefaults(x, kind.slice(2)); }
        else if (kind.startsWith("T:") && v) fillDefaults(v, kind.slice(2));
    }
  }
  return o;
}
