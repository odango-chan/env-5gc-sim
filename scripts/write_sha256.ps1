[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$ArchivePath
)

$archive = Get-Item -LiteralPath $ArchivePath
$hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $archive.FullName).Hash.ToLowerInvariant()
$checksumPath = "$($archive.FullName).sha256"
$checksumLine = "{0}  {1}`n" -f $hash, $archive.Name
[System.IO.File]::WriteAllText($checksumPath, $checksumLine, [System.Text.Encoding]::ASCII)
