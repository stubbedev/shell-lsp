use sha2::{Digest, Sha256};

pub const CHECKSUMS: &str = "SHA256SUMS";

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Os {
    Linux,
    Darwin,
    Windows,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Arch {
    Amd64,
    Arm64,
}

impl Os {
    fn name(self) -> &'static str {
        match self {
            Os::Linux => "linux",
            Os::Darwin => "darwin",
            Os::Windows => "windows",
        }
    }

    fn executable_suffix(self) -> &'static str {
        match self {
            Os::Windows => ".exe",
            Os::Linux | Os::Darwin => "",
        }
    }
}

impl Arch {
    fn name(self) -> &'static str {
        match self {
            Arch::Amd64 => "amd64",
            Arch::Arm64 => "arm64",
        }
    }
}

pub fn asset_name(server: &str, tag: &str, os: Os, arch: Arch) -> String {
    format!(
        "{server}-{tag}-{}-{}{}",
        os.name(),
        arch.name(),
        os.executable_suffix()
    )
}

pub fn expected_checksum(sums: &str, name: &str) -> Result<String, String> {
    let mut found = None;
    for (index, line) in sums.lines().enumerate() {
        if line.trim().is_empty() {
            continue;
        }
        let (digest, file) = parse_checksum_line(line).ok_or_else(|| {
            format!(
                "{CHECKSUMS} line {} is not \"<sha256>  <file>\": {line:?}",
                index + 1
            )
        })?;
        if file != name {
            continue;
        }
        if found.is_some() {
            return Err(format!("{CHECKSUMS} lists {name} more than once"));
        }
        found = Some(digest.to_owned());
    }
    found.ok_or_else(|| format!("{CHECKSUMS} has no entry for {name}"))
}

fn parse_checksum_line(line: &str) -> Option<(&str, &str)> {
    let (digest, rest) = line.split_once(' ')?;
    let file = rest.strip_prefix(' ').or_else(|| rest.strip_prefix('*'))?;
    let hex = digest.len() == 64
        && digest
            .bytes()
            .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b));
    (hex && !file.is_empty()).then_some((digest, file))
}

pub fn sha256_hex(bytes: &[u8]) -> String {
    Sha256::digest(bytes)
        .iter()
        .map(|b| format!("{b:02x}"))
        .collect()
}

pub fn verify(name: &str, bytes: &[u8], expected: &str) -> Result<(), String> {
    let actual = sha256_hex(bytes);
    if actual != expected {
        return Err(format!(
            "{name} has SHA-256 {actual}, but {CHECKSUMS} lists {expected}; refusing to run it"
        ));
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    const EMPTY: &str = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855";

    #[test]
    fn names_assets_like_the_release_workflow() {
        assert_eq!(
            asset_name("shell-lsp", "v1.2.3", Os::Linux, Arch::Amd64),
            "shell-lsp-v1.2.3-linux-amd64"
        );
        assert_eq!(
            asset_name("shell-lsp", "v1.2.3", Os::Darwin, Arch::Arm64),
            "shell-lsp-v1.2.3-darwin-arm64"
        );
        assert_eq!(
            asset_name("shell-lsp", "v1.2.3-rc.1", Os::Windows, Arch::Arm64),
            "shell-lsp-v1.2.3-rc.1-windows-arm64.exe"
        );
    }

    #[test]
    fn finds_the_digest_of_one_file_in_text_and_binary_mode() {
        let sums =
            format!("{EMPTY}  shell-lsp-v1-linux-amd64\n{EMPTY} *shell-lsp-v1-windows-amd64.exe\n");
        assert_eq!(
            expected_checksum(&sums, "shell-lsp-v1-linux-amd64").as_deref(),
            Ok(EMPTY)
        );
        assert_eq!(
            expected_checksum(&sums, "shell-lsp-v1-windows-amd64.exe").as_deref(),
            Ok(EMPTY)
        );
    }

    #[test]
    fn rejects_missing_duplicate_and_malformed_entries() {
        let line = format!("{EMPTY}  a\n");
        assert!(
            expected_checksum(&line, "b")
                .unwrap_err()
                .contains("no entry for b")
        );
        assert!(
            expected_checksum(&line.repeat(2), "a")
                .unwrap_err()
                .contains("more than once")
        );
        assert!(
            expected_checksum("<html>Not Found</html>\n", "a")
                .unwrap_err()
                .contains("line 1")
        );
        assert!(expected_checksum(&format!("{}  a\n", EMPTY.to_uppercase()), "a").is_err());
    }

    #[test]
    fn verifies_bytes_against_the_listed_digest() {
        assert_eq!(verify("a", b"", EMPTY), Ok(()));
        assert!(
            verify("a", b"tampered", EMPTY)
                .unwrap_err()
                .contains("refusing to run it")
        );
    }
}
