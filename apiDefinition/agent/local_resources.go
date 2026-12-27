package agent

// 文件职责：固定 Windows x64 引擎和模型的发布版本、字节数与摘要。使用：后端生成资源列表及下载。边界：前端仅提交资源标识。

// LocalResource 描述一个经过版本锁定的下载文件，大小以字节计。
type LocalResource struct {
	URL    string
	SHA256 string
	Size   int64
}

// ReleaseAssetBase 指向 llama.cpp 官方发布附件，下载时请求二进制内容。
const ReleaseAssetBase = "https://api.github.com/repos/ggml-org/llama.cpp/releases/assets/"

// LocalEngineResources 保存 b13729 的引擎和必要运行库，按顺序下载并解压。
var LocalEngineResources = map[string][]LocalResource{
	"cpu":    {{ReleaseAssetBase + "950670378", "3b6294cce190079e62d8d331557991d0ce88108451f1d34b4b187679eb6e1f4a", 27791543}},
	"vulkan": {{ReleaseAssetBase + "950679490", "7d44fb73f38344cdcf69d92e1617586d34074e32ac7ec53c9c27d924f772edb2", 31196067}},
	"cuda": {
		{ReleaseAssetBase + "950671144", "26377c007dbbbff7406965080f86945ebed141435567a11467a517468c1f29f3", 392404379},
		{ReleaseAssetBase + "950657865", "8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6", 391443627},
	},
}

// LocalModelResources 以模型文件名关联官方仓库固定提交和 LFS 摘要。
var LocalModelResources = map[string]LocalResource{
	"Qwen3-0.6B-Q8_0.gguf": {"https://huggingface.co/Qwen/Qwen3-0.6B-GGUF/resolve/23749fefcc72300e3a2ad315e1317431b06b590a/Qwen3-0.6B-Q8_0.gguf", "9465e63a22add5354d9bb4b99e90117043c7124007664907259bd16d043bb031", 639446688},
	"Qwen3-1.7B-Q8_0.gguf": {"https://huggingface.co/Qwen/Qwen3-1.7B-GGUF/resolve/90862c4b9d2787eaed51d12237eafdfe7c5f6077/Qwen3-1.7B-Q8_0.gguf", "061b54daade076b5d3362dac252678d17da8c68f07560be70818cace6590cb1a", 1834426016},
	"Qwen3-4B-Q4_K_M.gguf": {"https://huggingface.co/Qwen/Qwen3-4B-GGUF/resolve/bc640142c66e1fdd12af0bd68f40445458f3869b/Qwen3-4B-Q4_K_M.gguf", "7485fe6f11af29433bc51cab58009521f205840f5b4ae3a32fa7f92e8534fdf5", 2497280256},
}
