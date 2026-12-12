mod release;

use std::fs;

use release::{Arch, CHECKSUMS, Os};
use zed_extension_api::{
    self as zed, DownloadedFileType, GithubReleaseOptions, LanguageServerId,
    LanguageServerInstallationStatus, Result, Worktree, serde_json, settings::LspSettings,
};

const SERVER: &str = "shell-lsp";
const REPOSITORY: &str = "stubbedev/shell-lsp";
const SETTINGS_SECTION: &str = "shellLsp";
const DOWNLOADS_PREFIX: &str = "shell-lsp-";

struct ShellLsp {
    downloaded: Option<String>,
}

impl ShellLsp {
    fn server_path(&mut self, id: &LanguageServerId, worktree: &Worktree) -> Result<String> {
        if let Some(path) = worktree.which(SERVER) {
            return Ok(path);
        }
        if let Some(path) = self.downloaded.as_ref().filter(|path| is_file(path)) {
            return Ok(path.clone());
        }
        zed::set_language_server_installation_status(
            id,
            &LanguageServerInstallationStatus::CheckingForUpdate,
        );
        let path = download_latest(id).inspect_err(|error| {
            zed::set_language_server_installation_status(
                id,
                &LanguageServerInstallationStatus::Failed(error.clone()),
            );
        })?;
        zed::set_language_server_installation_status(id, &LanguageServerInstallationStatus::None);
        self.downloaded = Some(path.clone());
        Ok(path)
    }
}

impl zed::Extension for ShellLsp {
    fn new() -> Self {
        ShellLsp { downloaded: None }
    }

    fn language_server_command(
        &mut self,
        id: &LanguageServerId,
        worktree: &Worktree,
    ) -> Result<zed::Command> {
        let binary = LspSettings::for_worktree(id.as_ref(), worktree)?.binary;
        let configured = binary.as_ref().and_then(|binary| binary.path.clone());
        let command = match configured {
            Some(path) => path,
            None => self.server_path(id, worktree)?,
        };
        let mut env = worktree.shell_env();
        let mut args = Vec::new();
        if let Some(binary) = binary {
            env.extend(binary.env.into_iter().flatten());
            args = binary.arguments.unwrap_or_default();
        }
        Ok(zed::Command { command, args, env })
    }

    fn language_server_initialization_options(
        &mut self,
        id: &LanguageServerId,
        worktree: &Worktree,
    ) -> Result<Option<serde_json::Value>> {
        Ok(LspSettings::for_worktree(id.as_ref(), worktree)?.initialization_options)
    }

    fn language_server_workspace_configuration(
        &mut self,
        id: &LanguageServerId,
        worktree: &Worktree,
    ) -> Result<Option<serde_json::Value>> {
        let settings = LspSettings::for_worktree(id.as_ref(), worktree)?.settings;
        Ok(settings.map(|settings| serde_json::json!({ SETTINGS_SECTION: settings })))
    }
}

fn is_file(path: &str) -> bool {
    fs::metadata(path).is_ok_and(|metadata| metadata.is_file())
}

fn platform() -> Result<(Os, Arch)> {
    let (os, arch) = zed::current_platform();
    let os = match os {
        zed::Os::Linux => Os::Linux,
        zed::Os::Mac => Os::Darwin,
        zed::Os::Windows => Os::Windows,
    };
    let arch = match arch {
        zed::Architecture::X8664 => Arch::Amd64,
        zed::Architecture::Aarch64 => Arch::Arm64,
        zed::Architecture::X86 => {
            return Err(format!(
                "{REPOSITORY} publishes no 32-bit x86 binary; install {SERVER} yourself and set lsp.{SERVER}.binary.path"
            ));
        }
    };
    Ok((os, arch))
}

fn download_latest(id: &LanguageServerId) -> Result<String> {
    let (os, arch) = platform()?;
    let latest = zed::latest_github_release(
        REPOSITORY,
        GithubReleaseOptions {
            require_assets: true,
            pre_release: false,
        },
    )
    .map_err(|error| format!("looking up the latest {REPOSITORY} release: {error}"))?;
    let name = release::asset_name(SERVER, &latest.version, os, arch);
    let dir = format!("{DOWNLOADS_PREFIX}{}", latest.version);
    let path = format!("{dir}/{name}");
    if is_file(&path) {
        return Ok(path);
    }
    let url_of = |asset_name: &str| {
        latest.assets.iter().find(|asset| asset.name == asset_name).map(|asset| asset.download_url.clone()).ok_or_else(
            || {
                format!(
                    "release {} of {REPOSITORY} has no {asset_name}; install {SERVER} yourself and set lsp.{SERVER}.binary.path",
                    latest.version
                )
            },
        )
    };
    let binary_url = url_of(&name)?;
    let sums_url = url_of(CHECKSUMS)?;

    zed::set_language_server_installation_status(
        id,
        &LanguageServerInstallationStatus::Downloading,
    );
    fs::create_dir_all(&dir).map_err(|error| format!("creating {dir}: {error}"))?;
    let sums_path = format!("{dir}/{CHECKSUMS}");
    let partial = format!("{path}.part");
    zed::download_file(&sums_url, &sums_path, DownloadedFileType::Uncompressed)
        .map_err(|error| format!("downloading {sums_url}: {error}"))?;
    let sums =
        fs::read_to_string(&sums_path).map_err(|error| format!("reading {sums_path}: {error}"))?;
    let expected = release::expected_checksum(&sums, &name)?;
    zed::download_file(&binary_url, &partial, DownloadedFileType::Uncompressed)
        .map_err(|error| format!("downloading {binary_url}: {error}"))?;
    let bytes = fs::read(&partial).map_err(|error| format!("reading {partial}: {error}"))?;
    if let Err(error) = release::verify(&name, &bytes, &expected) {
        fs::remove_file(&partial)
            .map_err(|remove| format!("{error}; removing {partial} failed too: {remove}"))?;
        return Err(error);
    }
    zed::make_file_executable(&partial)
        .map_err(|error| format!("making {partial} executable: {error}"))?;
    fs::rename(&partial, &path).map_err(|error| format!("moving {partial} to {path}: {error}"))?;
    remove_other_downloads(&dir)?;
    Ok(path)
}

fn remove_other_downloads(keep: &str) -> Result<()> {
    let entries =
        fs::read_dir(".").map_err(|error| format!("listing the extension directory: {error}"))?;
    for entry in entries {
        let entry = entry.map_err(|error| format!("listing the extension directory: {error}"))?;
        let name = entry.file_name();
        let Some(name) = name.to_str() else { continue };
        if name.starts_with(DOWNLOADS_PREFIX) && name != keep {
            fs::remove_dir_all(entry.path())
                .map_err(|error| format!("removing the old download {name}: {error}"))?;
        }
    }
    Ok(())
}

zed::register_extension!(ShellLsp);
