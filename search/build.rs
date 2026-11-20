// Код gRPC из proto/search/v1/search.proto. protox — компилятор proto на Rust: protoc ставить не нужно.
fn main() -> Result<(), Box<dyn std::error::Error>> {
    println!("cargo:rerun-if-changed=../proto/search/v1/search.proto");
    let files = protox::compile(["search/v1/search.proto"], ["../proto"])?;
    tonic_prost_build::configure()
        .build_client(false)
        .compile_fds(files)?;
    Ok(())
}
