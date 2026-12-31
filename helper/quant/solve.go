package quant

// 文件职责：校验量化输入并形成产线桥梁；使用：factory Solve 和对拍；边界：只计算，不写数据或代替游戏验收。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"math/big"
	"slices"
	"time"
)

// materialSolveTimeout 职责：限定量化耗时；使用：正式求解与候选预览；边界：调用方可提供更短的截止时间。
const materialSolveTimeout = 5 * time.Second

// MachineKind 职责：按原型返回参考机器类型和等级；使用：量化到生成桥梁；边界：不支持的设施返回 -1，不伪造可生成产线。
func MachineKind(id int) (int, int) {
	groups := [][]int{{2302, 2315, 2319}, {2303, 2304, 2305, 2318}, {2308}, {2309, 2317}, {2310}, {2901, 2902}}
	for typ, group := range groups {
		for lv, value := range group {
			if value == id {
				return typ + 1, lv + 1
			}
		}
	}
	return -1, 0
}

// WithUnlockedRecipes 职责：限定实际制造可用的配方；使用：读取存档科技后传入查询函数；边界：返回独立请求，nil 保留普通量化行为。
func (req Request) WithUnlockedRecipes(unlocked func(int) bool) Request {
	req.recipeUnlocked = unlocked
	return req
}

// WithByproductProducts 职责：开启按列表顺序消耗原订单余料的可选工序；使用：提交产业请求时设置候选产品；边界：空列表关闭，不改变原订单净交付。
func (req Request) WithByproductProducts(productIDs []int, onlySurplusInputs bool) Request {
	req.byproductProducts = slices.Clone(productIDs)
	req.onlySurplusInputs = onlySurplusInputs
	return req
}

// WithByproductOutputLimits 职责：按实际施工条件限制可选产量；使用：产业规划重试；边界：保留候选顺序与补料设置，零表示本次不加工该产品。
func (req Request) WithByproductOutputLimits(limits map[int]float64) Request {
	req.byproductOutputLimits = maps.Clone(limits)
	return req
}

// limitByproductQuantity 职责：在物料上限内进一步约束可选交付；使用：按固定产量回求辅料前；边界：不直接修改配方执行量或库存。
func (req Request) limitByproductQuantity(itemID int, maximum *big.Rat) *big.Rat {
	if rate, ok := req.byproductOutputLimits[itemID]; ok && !math.IsNaN(rate) && !math.IsInf(rate, 0) {
		if cap := materialNumber(max(0, rate)); cap.Cmp(maximum) < 0 {
			return cap
		}
	}
	return maximum
}

// unlockedChoices 职责：替换尚未解锁的默认制造配方；使用：存档模式构图前；边界：保留玩家显式选择，实际执行时再报告锁定配方，外供及未使用的配方不阻塞规划。
func (req Request) unlockedChoices(d *Dataset) map[string]int {
	choices := maps.Clone(req.Scheme.ItemRecipeChoices)
	for name, indices := range d.Choices {
		if choices[name] != 0 || req.Settings.MineralizeList[name] || slices.Contains(req.Settings.DirectResourceItemIDs, d.ByName[name].ID) || req.recipeUnlocked(d.Recipes[indices[0]].ID) {
			continue
		}
		alternative := slices.IndexFunc(indices, func(i int) bool { return req.recipeUnlocked(d.Recipes[i].ID) })
		if alternative >= 0 {
			if choices == nil {
				choices = make(map[string]int)
			}
			choices[name] = alternative + 1
		}
	}
	return choices
}

// prepareMaterialGraph 职责：校验主目标并解析所用配方；使用：量化与余料预览的共同入口；边界：只回填本次请求副本的自动解锁选项。
func prepareMaterialGraph(req *Request) (*graph, *rates, error) {
	if len(req.Targets) == 0 || len(req.Targets) > 100 {
		return nil, nil, qerror("Q_E_BAD_REQUEST", "请设置 1 到 100 个正产量目标")
	}
	d, err := LoadDataset(req.Dataset)
	if err != nil {
		return nil, nil, err
	}
	needs := newRates()
	for _, target := range req.Targets {
		if target.RatePerMinute <= 0 || target.RatePerMinute > 1e9 || math.IsNaN(target.RatePerMinute) || math.IsInf(target.RatePerMinute, 0) {
			return nil, nil, qerror("Q_E_BAD_REQUEST", "目标每分钟产量必须为有限正数，且不超过 10 亿")
		}
		item, ok := d.ByID[target.ItemID]
		if !ok {
			return nil, nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("物品 %d 不在数据集中", target.ItemID))
		}
		if len(d.Choices[item.Name]) == 0 && !d.ExternalOnly[item.Name] && !req.Settings.MineralizeList[item.Name] {
			return nil, nil, qerror("Q_E_NO_RECIPE", fmt.Sprintf("物品 %d %s 没有配方", item.ID, item.Name))
		}
		needs.add(item.Name, target.RatePerMinute)
	}
	if req.recipeUnlocked != nil {
		req.Scheme.ItemRecipeChoices = req.unlockedChoices(d)
	}
	g, err := makeGraph(d, req.Scheme, req.Settings)
	return g, needs, err
}

// Solve 职责：执行有界量化；使用：工作区目标请求；边界：最多 5 秒，失败不返回部分结果。
// 逻辑流：1. 校验目标和版本 => 2. 建立所选配方依赖 => 3. 联立净物料并核算余料加工 => 4. 取整与能力 => 5. 守恒流图、联产收支及稳定指纹。
func Solve(parent context.Context, req Request) (Result, error) {
	out := Result{Productions: []Production{}, RawInputs: []ItemRate{}, ExternalInputItemIDs: []int{}, Leftovers: []ItemRate{}, KeyItems: []int{}, Warnings: []string{}}
	ctx, cancel := context.WithTimeout(parent, materialSolveTimeout)
	defer cancel()
	g, needs, err := prepareMaterialGraph(&req)
	if err != nil {
		return out, err
	}
	if ctx.Err() != nil {
		return out, qerror("Q_E_TIMEOUT", "量化超过 5 秒")
	}
	materials, err := g.calculateMaterials(ctx, needs)
	if err != nil {
		return out, err
	}
	cost := materials.cost
	if len(req.byproductProducts) != 0 && len(materials.leftovers) != 0 {
		var extraCost float64
		out.ByproductTargets, extraCost = g.useByproductProducts(ctx, req, materials.executions, materials.leftovers)
		cost += extraCost
	}
	out.Targets = append(slices.Clone(req.Targets), out.ByproductTargets...)
	d := g.dataset
	out.Dataset = d.Info.Key
	out.DataVersion = d.Info.DataVersion
	out.GameVersion = d.Info.GameVersion
	out.LPCost = cost
	out.Amounts = make(map[string]float64, len(materials.executions))
	req.Dataset = d.Info.Key
	req.Settings = g.settings
	canonical, err := json.Marshal(struct {
		Request          Request
		Version          string
		ByproductTargets []Target `json:"byproductTargets,omitempty"`
	}{req, d.Info.DataVersion, out.ByproductTargets})
	if err != nil {
		return out, qerror("Q_E_BAD_REQUEST", "配置包含非有限值")
	}
	sum := sha256.Sum256(canonical)
	out.PlanID = hex.EncodeToString(sum[:16])
	for _, name := range g.keys {
		out.KeyItems = append(out.KeyItems, d.ByName[name].ID)
	}
	selfWarning := false
	for _, name := range g.order {
		execution := materials.executions[name]
		if execution == nil || execution.Sign() <= 0 {
			continue
		}
		amount, _ := execution.Float64()
		out.Amounts[name] = amount
		if amount <= 1e-8 {
			continue
		}
		n := g.nodes[name]
		if *g.settings.ProliferateItself && !n.raw && n.scheme.ProductionMode > 0 && n.scheme.IncreasePoints > 0 && !selfWarning {
			out.Warnings = append(out.Warnings, "当前蓝图未生成增产剂自喷设施；已忽略自喷节省假设，内产与外供增产剂均按未自喷消耗计算，不要求预喷增产剂")
			selfWarning = true
		}
		if n.invalid != "" {
			return Result{}, qerror("Q_E_NO_RECIPE", n.invalid)
		}
		typ, lv := MachineKind(n.factory.ID)
		if n.raw || typ < 0 {
			out.RawInputs = append(out.RawInputs, ItemRate{ItemID: d.ByName[name].ID, Name: name, RatePerMinute: amount})
			if n.raw && !n.directResource && !n.unsupportedFactory && (!d.ExternalOnly[name] || g.settings.MineralizeList[name]) {
				out.ExternalInputItemIDs = append(out.ExternalInputItemIDs, d.ByName[name].ID)
			}
			if n.unsupportedFactory {
				out.UnsupportedInputs = append(out.UnsupportedInputs, out.RawInputs[len(out.RawInputs)-1])
				out.Warnings = append(out.Warnings, fmt.Sprintf("%s 的设施 %s 不在六类可生成制造设备中，需外部供应；其功耗未计入制造功耗", name, n.factory.Name))
			}
			continue
		}
		exact, count, err := g.requiredProductionCount(req, name, amount)
		if err != nil {
			return Result{}, err
		}
		r := d.Recipes[n.recipe]
		level := 0
		if n.scheme.IncreasePoints > 0 {
			level = 1
			if n.scheme.IncreasePoints >= 2 {
				level = 2
			}
			if n.scheme.IncreasePoints >= 4 {
				level = 3
			}
		}
		p := Production{RecipeID: r.ID, MachineCount: count, ExactMachineCount: exact, RoundingMargin: float64(count) - exact, MachineType: typ, MachineLv: lv, BeltLv: 1, MachineID: n.factory.ID, OutputCount: amount, MainItemID: d.ByName[name].ID, ProductionMode: blueprintMode(n.scheme.ProductionMode), ProliferatorMode: n.scheme.ProductionMode, IncreaseLv: level, IncreasePoints: n.scheme.IncreasePoints}
		power := 1.
		if n.scheme.ProductionMode > 0 {
			_, _, power = effects(n.scheme.IncreasePoints)
		}
		p.PowerMW = exact * n.factory.WorkEnergyPerTick * .00006 * power
		p.Inputs, p.Outputs = flows(d, n, amount)
		p.Capacity, err = productionCapacity(d, n, p)
		if err != nil {
			return Result{}, err
		}
		out.Productions = append(out.Productions, p)
		out.MachineCount += count
		out.PowerMW += p.PowerMW
	}
	attributeTargets(&out)
	out.Leftovers = g.materialLeftovers(materials.leftovers)
	if ctx.Err() != nil {
		return Result{}, qerror("Q_E_TIMEOUT", "量化超过 5 秒")
	}
	flowGraph, err := BuildFlowGraphContext(ctx, out)
	if err != nil {
		return Result{}, err
	}
	out.FlowGraph = &flowGraph
	out.Byproducts = byproductBalances(d, out)
	out.Statistics, err = BuildStatistics(out)
	if err != nil {
		return Result{}, qerror("Q_E_STATISTICS", err.Error())
	}
	for _, balance := range out.Byproducts {
		if balance.SurplusPerMinute > 1e-8 {
			out.Warnings = append(out.Warnings, fmt.Sprintf("%s 持续过剩 %.6g/min：已优先分配内部需求，剩余需从副产物出口持续外运或消耗；出口或缓存装满会阻塞同配方的其他产物", balance.Name, balance.SurplusPerMinute))
		}
	}
	return out, nil
}

// requiredProductionCount 职责：校验实际制造使用的科技和能力，再核定机器数；使用：量化与预览主订单；边界：外供和不支持的设施由调用方先排除。
func (g *graph) requiredProductionCount(req Request, name string, amount float64) (float64, int, error) {
	n := g.nodes[name]
	r := g.dataset.Recipes[n.recipe]
	if req.recipeUnlocked != nil && !req.recipeUnlocked(r.ID) {
		return 0, 0, qerror("Q_E_RECIPE_LOCKED", fmt.Sprintf("当前存档尚未解锁「%s」配方", r.Name))
	}
	singleOutput := machineOutputPerMinute(n)
	if singleOutput <= 0 || math.IsNaN(singleOutput) || math.IsInf(singleOutput, 0) {
		return 0, 0, qerror("Q_E_BAD_REQUEST", "设备配置满负荷速率超出计算范围: "+name)
	}
	return requiredMachineCount(amount, singleOutput)
}

// attributeTargets 职责：沿物料流反向追溯每个目标依赖的产线；使用：Solve 末尾；边界：只读产线 Inputs/Outputs，循环由 visited 截断。
func attributeTargets(out *Result) {
	producers := map[int][]int{}
	for i, p := range out.Productions {
		out.Productions[i].TargetItemIDs = []int{}
		for _, v := range p.Outputs {
			producers[v.ItemID] = append(producers[v.ItemID], i)
		}
	}
	seen := map[int]bool{}
	for _, target := range out.Targets {
		if seen[target.ItemID] {
			continue
		}
		seen[target.ItemID] = true
		visited := map[int]bool{}
		queue := append([]int{}, producers[target.ItemID]...)
		for len(queue) > 0 {
			index := queue[0]
			queue = queue[1:]
			if visited[index] {
				continue
			}
			visited[index] = true
			out.Productions[index].TargetItemIDs = append(out.Productions[index].TargetItemIDs, target.ItemID)
			for _, v := range out.Productions[index].Inputs {
				queue = append(queue, producers[v.ItemID]...)
			}
		}
	}
}

// flows 职责：把单次执行物料换算为每分钟净流量；使用：节点图边；边界：同一物品出入相抵，主产物净值与 amount 一致。
func flows(d *Dataset, n *node, amount float64) ([]ItemRate, []ItemRate) {
	inputs, outputs := []ItemRate{}, []ItemRate{}
	if n.runNet <= 0 {
		return inputs, outputs
	}
	runs := amount / n.runNet
	for _, name := range n.runInputs.keys() {
		if v := (n.runInputs.values[name] - n.runOutputs.values[name]) * runs; v > 1e-9 {
			inputs = append(inputs, ItemRate{ItemID: d.ByName[name].ID, Name: name, RatePerMinute: v})
		}
	}
	for _, name := range n.runOutputs.keys() {
		if v := (n.runOutputs.values[name] - n.runInputs.values[name]) * runs; v > 1e-9 {
			outputs = append(outputs, ItemRate{ItemID: d.ByName[name].ID, Name: name, RatePerMinute: v})
		}
	}
	return inputs, outputs
}

// blueprintMode 职责：转换人工喷涂为游戏参数枚举；使用：量化桥梁；边界：无喷涂为 -1，额外产出为 0，加速为 1。
func blueprintMode(mode int) int {
	if mode == 0 {
		return -1
	}
	if mode == 1 || mode == 3 {
		return 1
	}
	return 0
}
