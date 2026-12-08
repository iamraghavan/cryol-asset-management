#Requires -Version 5.1
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
foreach ($name in @('Update-Cryol.ps1','Start-UpdatedCryol.ps1','Build-Updater.ps1')) {
    $tokens=$null; $errors=$null
    [Management.Automation.Language.Parser]::ParseFile((Join-Path $PSScriptRoot $name),[ref]$tokens,[ref]$errors) | Out-Null
    if ($errors.Count) { throw ($errors | Out-String) }
}
. (Join-Path $PSScriptRoot 'Update-Cryol.ps1') -ProjectPath 'C:\test-selected-path' -NoBrowser
if ($ProjectPath -ne 'C:\test-selected-path' -or !$NoBrowser) { throw 'Importing setup helpers overwrote updater arguments.' }
function Assert-Throws([scriptblock]$Action) {
    $failed=$false
    try { & $Action | Out-Null } catch { $failed=$true }
    if (!$failed) { throw 'Expected action to fail.' }
}
$test = Join-Path ([IO.Path]::GetTempPath()) ('cryol-updater-test-'+[guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $test | Out-Null
try {
    $db = Get-UpdateDatabase 'postgres://cryol:p%40ss%27word@127.0.0.1:55432/cryol_legacy?sslmode=disable'
    if ($db.Password -cne "p@ss'word" -or $db.Database -ne 'cryol_legacy' -or $db.Port -ne 55432) { throw 'Existing database URL did not round-trip.' }
    Assert-Throws { Get-UpdateDatabase 'postgres://x:y@remote:5432/cryol?sslmode=disable' }
    Assert-Throws { Get-UpdateDatabase 'postgres://x:y@localhost:5432/cryol?sslmode=require' }
    Assert-Throws { Get-UpdateDatabase 'postgres://x:y@localhost/cryol?sslmode=disable' }
    Assert-Throws { Assert-ManagedPath $test (Split-Path $test -Parent) }
    Assert-Throws { Assert-ManagedPath $test ($test+'-sibling\file') }
    Assert-Throws { Assert-ManagedPath $test (Join-Path $test '..\escaped') }
    Assert-ManagedPath $test (Join-Path $test 'inside\file') | Out-Null
    $old=Join-Path $test 'old'; $new=Join-Path $test 'new'
    foreach ($root in @($old,$new)) { New-Item -ItemType Directory -Path (Join-Path $root 'apps/server/migrations') -Force | Out-Null }
    $file='apps/server/migrations/00001_initial.sql'
    [IO.File]::WriteAllText((Join-Path $old $file),"SELECT 1;`r`n")
    [IO.File]::WriteAllText((Join-Path $new $file),"SELECT 1;`n")
    Assert-MigrationUpgrade $old $new 1
    Assert-Throws { Assert-MigrationUpgrade $old $new 2 }
    [IO.File]::WriteAllText((Join-Path $new $file),'SELECT 2;')
    Assert-Throws { Assert-MigrationUpgrade $old $new 1 }
    Remove-Item -LiteralPath (Join-Path $new $file)
    Assert-Throws { Assert-MigrationUpgrade $old $new 1 }
    # Real Git: a forward history is accepted; local divergence and dirty files are detected.
    Invoke-Native 'git.exe' @('init','--quiet',$old)
    Invoke-UpdateGit $old @('config','user.name','Updater test') | Out-Null
    Invoke-UpdateGit $old @('config','user.email','updater-test@example.invalid') | Out-Null
    Invoke-UpdateGit $old @('add','.') | Out-Null
    Invoke-UpdateGit $old @('commit','--quiet','-m','initial') | Out-Null
    $initial=Invoke-UpdateGit $old @('rev-parse','HEAD')
    Set-Content -LiteralPath (Join-Path $old 'new.txt') -Value 'new'
    if (!(Invoke-UpdateGit $old @('status','--porcelain','--untracked-files=all'))) { throw 'Untracked work was not detected.' }
    Invoke-UpdateGit $old @('add','.') | Out-Null
    Invoke-UpdateGit $old @('commit','--quiet','-m','forward') | Out-Null
    $forward=Invoke-UpdateGit $old @('rev-parse','HEAD')
    Invoke-UpdateGit $old @('merge-base','--is-ancestor',$initial,$forward) | Out-Null
    Assert-Throws { Invoke-UpdateGit $old @('merge-base','--is-ancestor',$forward,$initial) }
    # Git's owner simulation reproduces an elevated launcher reading a checkout
    # owned by a different Windows account, including clone's upload-pack child.
    $previousOwnerTest=$env:GIT_TEST_ASSUME_DIFFERENT_OWNER
    $previousGitGlobal=$env:GIT_CONFIG_GLOBAL
    $previousGitSystem=$env:GIT_CONFIG_NOSYSTEM
    $configBefore=@(& git.exe config --global --get-all safe.directory) -join "`n"
    try {
        $env:GIT_TEST_ASSUME_DIFFERENT_OWNER='1'
        $env:GIT_CONFIG_NOSYSTEM='1'
        $env:GIT_CONFIG_GLOBAL=Join-Path $test 'isolated-gitconfig'
        [IO.File]::WriteAllText($env:GIT_CONFIG_GLOBAL,'')
        Assert-Throws { Invoke-Native 'git.exe' @('-C',$old,'rev-parse','--show-toplevel') }
        $trusted=Join-Path $test 'trusted-clone'
        Copy-UpdateCheckout $old $trusted
        Invoke-UpdateGit $trusted @('checkout','--detach',$forward) | Out-Null
        if ((Invoke-UpdateGit $trusted @('rev-parse','HEAD')) -ne $forward) { throw 'Cross-owner clone did not check out the expected version.' }
    } finally { $env:GIT_TEST_ASSUME_DIFFERENT_OWNER=$previousOwnerTest; $env:GIT_CONFIG_GLOBAL=$previousGitGlobal; $env:GIT_CONFIG_NOSYSTEM=$previousGitSystem }
    if ((@(& git.exe config --global --get-all safe.directory) -join "`n") -cne $configBefore) { throw 'Updater changed global Git trust configuration.' }
    # Concurrent updater file lock cannot be acquired twice.
    $first=[IO.File]::Open((Join-Path $test 'lock'),[IO.FileMode]::OpenOrCreate,[IO.FileAccess]::ReadWrite,[IO.FileShare]::None)
    try { Assert-Throws { [IO.File]::Open((Join-Path $test 'lock'),[IO.FileMode]::OpenOrCreate,[IO.FileAccess]::ReadWrite,[IO.FileShare]::None) } } finally { $first.Dispose() }
    Write-Host 'Updater parsing, parameters, credentials, paths, migrations, Git history, cross-owner clone, global trust preservation and concurrency checks passed.'
} finally {
    $resolved=[IO.Path]::GetFullPath($test)
    if (!$resolved.StartsWith([IO.Path]::GetFullPath([IO.Path]::GetTempPath()),[StringComparison]::OrdinalIgnoreCase) -or (Split-Path $resolved -Leaf) -notlike 'cryol-updater-test-*') { throw 'Unexpected test cleanup path.' }
    Remove-Item -LiteralPath $resolved -Recurse -Force
}
$global:LASTEXITCODE=0
