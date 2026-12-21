package com.ailever.ainpc;

import java.net.URI;
import java.net.URISyntaxException;

final class ServiceOrigin {
    static final String URL = "https://aic.seami.cloud/";
    private static final String HOST = URI.create(URL).getHost();

    private ServiceOrigin() {}

    static boolean allows(String value) {
        if (value == null) return false;
        try {
            URI url = new URI(value);
            return "https".equalsIgnoreCase(url.getScheme())
                && HOST.equalsIgnoreCase(url.getHost())
                && url.getRawUserInfo() == null
                && (url.getPort() == -1 || url.getPort() == 443);
        } catch (URISyntaxException ignored) {
            return false;
        }
    }
}

