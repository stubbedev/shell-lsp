use std::collections::BTreeSet;

const EXTENSION: &str = include_str!("../extension.toml");
const LANGUAGES: &str = include_str!("../../languages.json");

fn served_ids() -> BTreeSet<String> {
    let manifest: serde_json::Value =
        serde_json::from_str(LANGUAGES).expect("editors/languages.json is JSON");
    manifest["languages"]
        .as_array()
        .expect("editors/languages.json has a languages list")
        .iter()
        .map(|language| {
            language["languageId"]
                .as_str()
                .expect("every language has a languageId")
                .to_owned()
        })
        .collect()
}

#[test]
fn maps_every_zed_language_to_a_language_the_server_serves_and_back() {
    let manifest: toml::Table = toml::from_str(EXTENSION).expect("extension.toml is TOML");
    let server = &manifest["language_servers"]["shell-lsp"];
    let languages: BTreeSet<&str> = server["languages"]
        .as_array()
        .expect("the server lists its languages")
        .iter()
        .map(|language| language.as_str().expect("a language is a name"))
        .collect();
    let ids = server["language_ids"]
        .as_table()
        .expect("the server maps languages to ids");
    let mapped: BTreeSet<&str> = ids.keys().map(String::as_str).collect();
    assert_eq!(
        mapped, languages,
        "language_ids must name exactly the languages the server attaches to"
    );

    let served = served_ids();
    let targets: BTreeSet<String> = ids
        .values()
        .map(|id| id.as_str().expect("a language id is a string").to_owned())
        .collect();
    assert_eq!(
        targets, served,
        "the Zed languages must map onto exactly the language ids `shell-lsp languages` serves"
    );
}
