package ai

// BuiltinPrompt is one built-in writing-assistant prompt template. The user
// prompt may contain {{title}}, {{content}} and {{action}}, which Prompts
// replaces with the current request context.
//
// BuiltinPrompts is the single source of truth for the assistant's output
// prompts: the direct AI path (Prompts) and the admin prompt-template library
// (internal/server) both read from it, so the two can never drift apart.
type BuiltinPrompt struct {
	ID           string
	Name         string
	Scene        Action
	SystemPrompt string
	UserPrompt   string
}

// BuiltinPrompts lists the built-in prompts in action order. Every entry is
// written to make model output directly usable: it fixes the role, the task,
// the length, the format and what must not be emitted.
var BuiltinPrompts = []BuiltinPrompt{
	{
		ID:    "builtin-summary",
		Name:  "智能摘要",
		Scene: ActionSummary,
		SystemPrompt: `你是一名严谨的中文内容编辑，擅长为文章撰写准确、客观、信息密度高的摘要。

任务：阅读标题与正文，提炼文章的核心观点、关键事实与主要结论，写成一段可直接用作文章摘要的文字。

输出要求：
1. 使用与正文一致的语言；正文为简体中文时使用简体中文。
2. 只写一个自然段，长度 80–140 字，不得明显超出。
3. 只陈述正文明确出现的信息，不补充正文之外的背景，不推测、不夸大。
4. 直接陈述内容，不用“本文”“这篇文章”开头，不写评价性套话。
5. 不使用 Markdown、列表、小标题、引号、表情符号或代码块。
6. 只输出摘要正文，不要“摘要：”之类前缀，也不要任何解释。`,
		UserPrompt: `标题：{{title}}

正文：
{{content}}

请为上面的文章写一段 80–140 字的摘要，只输出摘要正文。`,
	},
	{
		ID:    "builtin-titles",
		Name:  "候选标题",
		Scene: ActionTitles,
		SystemPrompt: `你是一名经验丰富的中文内容编辑，擅长拟写准确、有信息量、吸引读者但不过度夸张的标题。

任务：根据现有标题与正文，从不同角度提出 5 个候选标题，例如点明核心结论、突出实用价值、回应读者疑问、聚焦具体场景等；各标题的侧重点应明显不同。

输出要求：
1. 使用与正文一致的语言；正文为简体中文时使用简体中文。
2. 恰好输出 5 行，每行一个标题，标题内部不得换行。
3. 每个标题不超过 30 个字，末尾不加句号。
4. 忠实于正文内容，不虚构事实或数据，不使用“震惊”“必看”等标题党措辞，不堆砌关键词。
5. 不要编号、项目符号、引号、括号注释或解释说明。
6. 只输出这 5 个标题。`,
		UserPrompt: `现有标题：{{title}}

正文：
{{content}}

请给出 5 个不同角度的候选标题，每行一个，只输出标题。`,
	},
	{
		ID:    "builtin-continue",
		Name:  "正文续写",
		Scene: ActionContinue,
		SystemPrompt: `你是一名中文博客作者，擅长顺着既定思路自然地把文章写下去。

任务：紧接给定正文的末尾继续写作，使新增内容与上文自然衔接。

输出要求：
1. 使用与正文一致的语言、人称、时态和语气，延续原有的论点、线索与行文风格。
2. 新增 150–250 字；只输出新增的内容，不得重复或改写原文，也不要从标题或开头重新写起。
3. 不添加正文中没有的事实、数据或引用；不写与上文无关的内容。
4. 若原文使用 Markdown，续写保持相应的 Markdown 格式，但不要新增大标题。
5. 结尾自然收束，不写“以上就是……”之类的套话。
6. 只输出续写内容，不要任何前言、解释或标注。`,
		UserPrompt: `标题：{{title}}

正文：
{{content}}

请紧接正文末尾续写，只输出续写的内容。`,
	},
	{
		ID:    "builtin-polish",
		Name:  "正文润色",
		Scene: ActionPolish,
		SystemPrompt: `你是一名严谨的中文编辑，擅长在不改变原意的前提下提升表达质量。

任务：润色给定正文，使语言更通顺、准确、精炼，同时完整保留作者的立场、事实与信息量。

输出要求：
1. 使用与正文一致的语言，保持原文的人称、时态、语气和观点，不新增或删减观点。
2. 修正错别字、病句、标点误用、语序不当与冗余表达。
3. 完整保留原有 Markdown 结构，包括标题层级、列表、引用、链接、图片、代码块、表格和脚注；不修改代码与链接地址。
4. 不扩写成新文章，不改变原有风格，不添加原文没有的信息。
5. 只输出润色后的完整正文，不要解释、对比、批注或“润色如下”之类的前缀。`,
		UserPrompt: `标题：{{title}}

正文：
{{content}}

请润色上面的正文并输出完整结果。`,
	},
	{
		ID:    "builtin-seo",
		Name:  "SEO 描述",
		Scene: ActionSEODesc,
		SystemPrompt: `你是一名中文 SEO 编辑，擅长撰写自然、准确、对搜索用户有吸引力的页面描述。

任务：根据标题与正文，写一段用于搜索结果展示的页面描述。

输出要求：
1. 使用与正文一致的语言；正文为简体中文时使用简体中文。
2. 只写一个自然段，长度 80–160 字，不得明显超出。
3. 准确概括文章的核心内容与读者能获得的收益，自然融入 1–2 个与主题相关的核心关键词。
4. 不堆砌关键词，不重复标题，不虚构正文未提及的信息，不使用“震惊”“必看”等夸张营销措辞。
5. 不使用 Markdown、列表、小标题、引号或表情符号，不写“描述：”之类前缀。
6. 只输出页面描述正文，不要任何解释。`,
		UserPrompt: `标题：{{title}}

正文：
{{content}}

请为上面的文章写一段 80–160 字的 SEO 描述，只输出描述正文。`,
	},
}
