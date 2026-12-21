package com.ailever.ainpc;

public final class ServiceOriginTest {
    public static void main(String[] args) {
        check(true, ServiceOrigin.URL);
        check(true, "https://aic.seami.cloud:443/chat/codex");
        check(false, "http://aic.seami.cloud/");
        check(false, "https://aic.seami.cloud:59900/");
        check(false, "https://www.seami.cloud/");
        check(false, "file:///tmp/ainpc.html");
        check(false, "https://user@aic.seami.cloud/");
        check(false, "https://aic.seami.cloud.example.test/");
        check(false, null);
        System.out.println("PASS: Android service origin policy");
    }

    private static void check(boolean expected, String url) {
        if (ServiceOrigin.allows(url) != expected) throw new AssertionError("Unexpected result: " + url);
    }
}


