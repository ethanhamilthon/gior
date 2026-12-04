use super::{Config, CoreOptions};
#[test]
fn missing_explicit_config_fails() {
    let opts = CoreOptions {
        config: Some("/no/such/init.lua".into()),
        ..Default::default()
    };
    assert!(
        Config::new(opts)
            .unwrap_err()
            .to_string()
            .contains("--config")
    );
}
