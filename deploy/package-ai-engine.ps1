# 职责：将同一版本的三套 Windows 运行时打成一个引擎包。
# 使用：传入已解压、含依赖与许可的三个目录，输出 ZIP 和下载校验值。
# 边界：不下载二进制、不收录模型、不覆盖已有发布物。
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$CpuDir,
    [Parameter(Mandatory)][string]$VulkanDir,
    [Parameter(Mandatory)][string]$CudaDir,
    [Parameter(Mandatory)][string]$Version,
    [Parameter(Mandatory)][string]$OutputZip
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$target = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputZip)
if ([IO.Path]::GetExtension($target) -ne '.zip' -or (Test-Path -LiteralPath $target)) {
    throw '请指定尚不存在的 .zip 输出文件'
}
$inputs = [ordered]@{ cpu = $CpuDir; vulkan = $VulkanDir; cuda = $CudaDir }
$files = [ordered]@{}
$total = 0L
foreach ($backend in $inputs.Keys) {
    $root = (Get-Item -LiteralPath $inputs[$backend]).FullName
    if (!(Test-Path -LiteralPath (Join-Path $root 'llama-server.exe') -PathType Leaf)) {
        throw "$backend 缺少 llama-server.exe"
    }
    foreach ($file in Get-ChildItem -LiteralPath $root -File -Recurse) {
        if ($file.Extension -eq '.gguf' -or $file.Length -gt 512MB -or $file.Attributes.HasFlag([IO.FileAttributes]::ReparsePoint)) {
            throw "不支持打包 $($file.FullName)"
        }
        $total += $file.Length
        $name = $file.FullName.Substring($root.Length).TrimStart('\').Replace('\', '/')
        $files["$backend/$name"] = $file.FullName
    }
}
if ($total -gt (2GB - 1MB) -or $files.Count -ge 10000) { throw '超出盒子 ZIP 解压上限，请移除无关文件' }
$temp = "$target.$([guid]::NewGuid()).tmp"
try {
    $zip = [IO.Compression.ZipFile]::Open($temp, [IO.Compression.ZipArchiveMode]::Create)
    try {
        foreach ($name in $files.Keys) {
            [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, $files[$name], $name)
        }
        $writer = [IO.StreamWriter]::new($zip.CreateEntry('manifest.json').Open())
        try { $writer.Write((@{version=$Version; backends=@($inputs.Keys)} | ConvertTo-Json)) }
        finally { $writer.Dispose() }
    } finally { $zip.Dispose() }
    [IO.File]::Move($temp, $target)
} finally {
    if (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp }
}
Get-FileHash -Algorithm SHA256 -LiteralPath $target | Format-List Path, Hash
