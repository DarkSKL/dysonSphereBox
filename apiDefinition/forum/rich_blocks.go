package forum

// 文件职责：声明论坛网页与收集表的协议载荷。
// 使用：发布、编辑、阅读与互动服务；边界：权限及统计由服务端裁决。

import "encoding/json"

// PostEmbed 职责：传递已保存网页块；使用：帖子详情；边界：下架内容由服务端过滤。
type PostEmbed struct {
	// ID 职责：标识网页块；使用：正文关联；边界：正整数。
	ID uint `json:"id"`
	// URL 职责：提供网页地址；使用：展开网页；边界：只接受公网 HTTPS。
	URL string `json:"url"`
	// Title 职责：保存显示标题；使用：网页块预览；边界：允许为空。
	Title string `json:"title"`
	// WidthMode 职责：保存网页宽度模式；使用：网页块布局；边界：full、compact 或 ratio16x9。
	WidthMode string `json:"widthMode"`
	// Height 职责：保存网页高度；使用：展开网页；边界：240 至 1200 像素。
	Height int `json:"height"`
	// State 职责：描述网页状态；使用：阅读占位；边界：visible 或 takenDown。
	State string `json:"state"`
}

// SurveyOption 职责：表示收集表选项；使用：题目设置与统计；边界：键在同表内唯一。
type SurveyOption struct {
	// Key 职责：提供选项稳定键；使用：填报与聚合；边界：同一题目中唯一。
	Key string `json:"key"`
	// Label 职责：提供可读选项名；使用：展示选项；边界：纯文本。
	Label string `json:"label"`
}

// PostSurvey 职责：传递收集表的阅读及互动快照；使用：详情与写接口；边界：服务端按当前读者裁决统计与权限。
type PostSurvey struct {
	// ID 职责：标识收集表；使用：正文关联；边界：正整数。
	ID uint `json:"id"`
	// Title 职责：提供收集表标题；使用：渲染问题；边界：最多 120 字符。
	Title string `json:"title"`
	// Description 职责：提供题目说明；使用：收集表预览；边界：最多 500 字符。
	Description string `json:"description"`
	// QuestionType 职责：声明题型；使用：选择输入方式；边界：single、multi 或 numeric。
	QuestionType string `json:"questionType"`
	// MaxChoices 职责：限制选项个数；使用：多选校验；边界：单选和数值固定为 1，多选为 0 时不限。
	MaxChoices int `json:"maxChoices"`
	// DefaultChart 职责：指定默认统计图；使用：初始化统计视图；边界：pie、line 或 bar。
	DefaultChart string `json:"defaultChart"`
	// Options 职责：提供题目选项；使用：显示或提交选项；边界：使用稳定的选项键。
	Options []SurveyOption `json:"options"`
	// AllowChange 职责：设置答后修改权限；使用：控制再次提交；边界：false 禁止已答读者更改。
	AllowChange bool `json:"allowChange"`
	// ResultVisibility 职责：设置结果可见性；使用：控制统计投影；边界：always 或 afterSubmit。
	ResultVisibility string `json:"resultVisibility"`
	// Deadline 职责：提供截止时间；使用：限制答题时段；边界：RFC3339 时间或缺省。
	Deadline *string `json:"deadline,omitempty"`
	// State 职责：标识收集表状态；使用：控制填报入口；边界：visible、closed 或 takenDown。
	State string `json:"state"`
	// IsExpired 职责：标识是否超过截止时间；使用：显示到期提示；边界：以服务端时钟为准。
	IsExpired bool `json:"isExpired"`
	// ResponseCount 职责：提供提交人数；使用：参与度与题型锁定；边界：一账号计一人。
	ResponseCount int64 `json:"responseCount"`
	// HasSubmitted 职责：标识当前读者是否已提交；使用：回显表单状态；边界：游客为 false。
	HasSubmitted bool `json:"hasSubmitted"`
	// MyChoices 职责：返回本人答案；使用：回显选项；边界：游客为空。
	MyChoices []string `json:"myChoices"`
	// CanSubmit 职责：指示当前读者可提交；使用：启用填报控件；边界：仍由服务端校验。
	CanSubmit bool `json:"canSubmit"`
	// CanViewResults 职责：指示当前读者可查看统计；使用：显示结果；边界：以服务端为准。
	CanViewResults bool `json:"canViewResults"`
	// Stats 职责：提供汇总统计；使用：绘制统计图；边界：结果不可见时为 null。
	Stats *SurveyStats `json:"stats"`
}

// SurveyStats 职责：描述收集表汇总；使用：图表；边界：多选时选择次数可超过人数。
type SurveyStats struct {
	// TotalResponses 职责：汇总答题人数；使用：结果摘要；边界：每账号计一人。
	TotalResponses int64 `json:"totalResponses"`
	// TotalSelections 职责：汇总选项次数；使用：构建分布；边界：多选可大于答题人数。
	TotalSelections int64 `json:"totalSelections"`
	// OptionCounts 职责：提供分类统计；使用：饼图及柱状图；边界：按选项键关联。
	OptionCounts []SurveyOptionCount `json:"optionCounts"`
	// DailySeries 职责：提供每日趋势；使用：折线图；边界：日期为上海时区。
	DailySeries []SurveyDailyCount `json:"dailySeries"`
}

// SurveyOptionCount 职责：描述单个选项的汇总；使用：统计图；边界：百分比由服务端计算。
type SurveyOptionCount struct {
	// Key 职责：标识统计选项；使用：与选项关联；边界：同一题目中唯一。
	Key string `json:"key"`
	// Label 职责：显示统计选项名；使用：图例；边界：纯文本。
	Label string `json:"label"`
	// Count 职责：保存选中次数；使用：图表数值；边界：非负。
	Count int64 `json:"count"`
	// Percent 职责：保存百分比数值；使用：饼图标签；边界：单位为百分比。
	Percent float64 `json:"percent"`
}

// SurveyDailyCount 职责：描述自然日统计；使用：趋势线；边界：上海时区。
type SurveyDailyCount struct {
	// Date 职责：提供统计日期；使用：时间轴；边界：YYYY-MM-DD。
	Date string `json:"date"`
	// Count 职责：提供当日答题人数；使用：总趋势；边界：非负。
	Count int64 `json:"count"`
	// OptionCounts 职责：提供分选项统计；使用：分组选项趋势；边界：未出现的键按零处理。
	OptionCounts map[string]int64 `json:"optionCounts"`
}

// PublishEmbedInput 职责：提交新增网页；使用：按槽位与正文绑定；边界：修改旧网页时使用新槽位。
type PublishEmbedInput struct {
	// Slot 职责：提供正文槽位；使用：绑定新增网页；边界：embed1 至 embed999999。
	Slot string `json:"slot"`
	// URL 职责：提供网页地址；使用：展开网页；边界：只接受公网 HTTPS。
	URL string `json:"url"`
	// Title 职责：保存显示标题；使用：网页块预览；边界：允许为空。
	Title string `json:"title"`
	// WidthMode 职责：保存网页宽度模式；使用：网页块布局；边界：full、compact 或 ratio16x9。
	WidthMode string `json:"widthMode"`
	// Height 职责：保存网页高度；使用：展开网页；边界：240 至 1200 像素。
	Height int `json:"height"`
}

// PublishSurveyInput 职责：提交新增收集表；使用：按槽位与正文绑定；边界：只可用于 Markdown 主帖。
type PublishSurveyInput struct {
	// Slot 职责：提供正文槽位；使用：绑定新增收集表；边界：survey1 至 survey999999。
	Slot string `json:"slot"`
	// Title 职责：提供收集表标题；使用：渲染问题；边界：最多 120 字符。
	Title string `json:"title"`
	// Description 职责：提供题目说明；使用：收集表预览；边界：最多 500 字符。
	Description string `json:"description"`
	// QuestionType 职责：声明题型；使用：选择输入方式；边界：single、multi 或 numeric。
	QuestionType string `json:"questionType"`
	// MaxChoices 职责：限制选项个数；使用：多选校验；边界：单选和数值固定为 1，多选为 0 时不限。
	MaxChoices int `json:"maxChoices"`
	// DefaultChart 职责：指定默认统计图；使用：初始化统计视图；边界：pie、line 或 bar。
	DefaultChart string `json:"defaultChart"`
	// Options 职责：提供题目选项；使用：显示或提交选项；边界：使用稳定的选项键。
	Options []SurveyOption `json:"options"`
	// AllowChange 职责：设置答后修改权限；使用：控制再次提交；边界：缺省由服务端默认允许更改。
	AllowChange *bool `json:"allowChange,omitempty"`
	// ResultVisibility 职责：设置结果可见性；使用：控制统计投影；边界：always 或 afterSubmit。
	ResultVisibility string `json:"resultVisibility"`
	// Deadline 职责：提供截止时间；使用：限制答题时段；边界：RFC3339 时间或缺省。
	Deadline *string `json:"deadline,omitempty"`
}

// UpdateSurveyInput 职责：就地更新保留的收集表；使用：编辑帖子；边界：缺省保留原字段，已有答案时锁定结构。
type UpdateSurveyInput struct {
	// ID 职责：标识收集表；使用：正文关联；边界：正整数。
	ID uint `json:"id"`
	// Title 职责：提供收集表标题；使用：渲染问题；边界：最多 120 字符。
	Title *string `json:"title,omitempty"`
	// Description 职责：提供题目说明；使用：收集表预览；边界：最多 500 字符。
	Description *string `json:"description,omitempty"`
	// QuestionType 职责：声明题型；使用：选择输入方式；边界：single、multi 或 numeric。
	QuestionType *string `json:"questionType,omitempty"`
	// MaxChoices 职责：限制选项个数；使用：多选校验；边界：单选和数值固定为 1，多选为 0 时不限。
	MaxChoices *int `json:"maxChoices,omitempty"`
	// DefaultChart 职责：指定默认统计图；使用：初始化统计视图；边界：pie、line 或 bar。
	DefaultChart *string `json:"defaultChart,omitempty"`
	// Options 职责：提供题目选项；使用：显示或提交选项；边界：使用稳定的选项键。
	Options []SurveyOption `json:"options,omitempty"`
	// AllowChange 职责：设置答后修改权限；使用：控制再次提交；边界：false 禁止已答读者更改。
	AllowChange *bool `json:"allowChange,omitempty"`
	// ResultVisibility 职责：设置结果可见性；使用：控制统计投影；边界：always 或 afterSubmit。
	ResultVisibility *string `json:"resultVisibility,omitempty"`
	// Deadline 职责：更新截止时间；使用：传 RFC3339 时间或 null；边界：缺省保留。
	Deadline *string `json:"deadline,omitempty"`
	// State 职责：更新收集表状态；使用：关闭或重开；边界：只允许 visible 或 closed。
	State *string `json:"state,omitempty"`
	// deadlinePresent 保留显式 null，用来区分清除截止时间和未编辑截止时间。
	deadlinePresent bool
}

// UnmarshalJSON 职责：保留截止时间字段是否存在；使用：Wails 入参解码；边界：显式 null 表示清除。
func (input *UpdateSurveyInput) UnmarshalJSON(data []byte) error {
	type fields UpdateSurveyInput
	var wire struct {
		*fields
		Deadline json.RawMessage `json:"deadline"`
	}
	*input = UpdateSurveyInput{}
	wire.fields = (*fields)(input)
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	input.deadlinePresent = len(wire.Deadline) != 0
	if input.deadlinePresent {
		return json.Unmarshal(wire.Deadline, &input.Deadline)
	}
	return nil
}

// MarshalJSON 职责：序列化局部更新；使用：multipart 帖子字段；边界：缺省截止时间从 JSON 省略。
func (input UpdateSurveyInput) MarshalJSON() ([]byte, error) {
	type fields UpdateSurveyInput
	if input.deadlinePresent && input.Deadline == nil {
		return json.Marshal(struct {
			fields
			Deadline *string `json:"deadline"`
		}{fields: fields(input)})
	}
	return json.Marshal(fields(input))
}

// SubmitSurveyResponseRequest 职责：封装选择答案；使用：桌面桥填报；边界：会话键只在桌面校验。
type SubmitSurveyResponseRequest struct {
	// SessionKey 职责：绑定当前账号；使用：验证会话；边界：不作为 HTTP 正文。
	SessionKey string `json:"sessionKey"`
	// SurveyID 职责：指定收集表；使用：生成路径；边界：正整数。
	SurveyID uint `json:"surveyId"`
	// Choices 职责：提交选项键；使用：写入本人答案；边界：不得为空。
	Choices []string `json:"choices"`
}

// SetSurveyStateRequest 职责：封装作者开关请求；使用：帖子详情；边界：权限由服务端验证。
type SetSurveyStateRequest struct {
	// SessionKey 职责：绑定当前账号；使用：验证会话；边界：不作为 HTTP 正文。
	SessionKey string `json:"sessionKey"`
	// SurveyID 职责：指定收集表；使用：生成路径；边界：正整数。
	SurveyID uint `json:"surveyId"`
	// State 职责：指定新状态；使用：关闭或重开；边界：只允许 visible 或 closed。
	State string `json:"state"`
}
