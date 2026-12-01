//! Runs `docs/contracts/fixtures/compression-target.json`, which the Go
//! server (`compression.ParseTarget`) runs too: a target is valid when it
//! decodes (serde, `deny_unknown_fields`, keys case-sensitive) and asks for a
//! positive `max_bytes`.

use compute_types::protocol::Target;
use serde_json::Value;

const CASES: &str = include_str!("../../../../docs/contracts/fixtures/compression-target.json");

fn parse(input: &Value) -> Result<Target, String> {
    let target: Target = serde_json::from_value(input.clone()).map_err(|e| e.to_string())?;
    match target.max_bytes {
        Some(n) if n > 0 => Ok(target),
        _ => Err("max_bytes must be a positive integer".into()),
    }
}

#[test]
fn shared_fixture_cases() {
    let cases: Vec<Value> = serde_json::from_str(CASES).unwrap();
    assert!(!cases.is_empty());
    for case in cases {
        let name = case["name"].as_str().unwrap();
        let result = parse(&case["input"]);
        match case.get("canonical") {
            Some(expected) => {
                let target = result.unwrap_or_else(|e| panic!("{name}: {e}"));
                assert_eq!(&serde_json::to_value(target).unwrap(), expected, "{name}");
            }
            None => assert!(result.is_err(), "{name}: expected rejection"),
        }
    }
}
