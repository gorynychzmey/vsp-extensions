CLASS ltc_vsp_form_service DEFINITION FINAL
  FOR TESTING
  DURATION SHORT
  RISK LEVEL HARMLESS.
  PRIVATE SECTION.
    DATA mo_cut TYPE REF TO zcl_vsp_form_service.

    METHODS setup.
    METHODS chooses_en_for_d_master FOR TESTING.
    METHODS chooses_de_for_e_master FOR TESTING.
    METHODS no_alternate_returns_initial FOR TESTING.
    METHODS reads_namespaced_text_rows FOR TESTING RAISING zcx_vsp_form.
    METHODS sets_upload_language_ns FOR TESTING.
    METHODS accepts_exact_persisted_rows FOR TESTING.
    METHODS rejects_missing_persisted_row FOR TESTING.
    METHODS rejects_changed_format FOR TESTING.
    METHODS rejects_changed_line FOR TESTING.
ENDCLASS.

CLASS ltc_vsp_form_service IMPLEMENTATION.
  METHOD setup.
    CREATE OBJECT mo_cut.
  ENDMETHOD.

  METHOD chooses_en_for_d_master.
    DATA(lt_languages) = VALUE zcl_vsp_form_service=>ty_ssf_iso_languages(
      ( spras = 'D' laiso = 'DE' )
      ( spras = 'E' laiso = 'EN' ) ).

    cl_abap_unit_assert=>assert_equals(
      exp = 'EN'
      act = mo_cut->ssf_alternate_iso( iv_master = 'D' it_languages = lt_languages ) ).
  ENDMETHOD.

  METHOD chooses_de_for_e_master.
    DATA(lt_languages) = VALUE zcl_vsp_form_service=>ty_ssf_iso_languages(
      ( spras = 'D' laiso = 'DE' )
      ( spras = 'E' laiso = 'EN' ) ).

    cl_abap_unit_assert=>assert_equals(
      exp = 'DE'
      act = mo_cut->ssf_alternate_iso( iv_master = 'E' it_languages = lt_languages ) ).
  ENDMETHOD.

  METHOD no_alternate_returns_initial.
    DATA(lt_languages) = VALUE zcl_vsp_form_service=>ty_ssf_iso_languages(
      ( spras = 'D' laiso = 'DE' ) ).

    cl_abap_unit_assert=>assert_initial(
      act = mo_cut->ssf_alternate_iso( iv_master = 'D' it_languages = lt_languages ) ).
  ENDMETHOD.

  METHOD reads_namespaced_text_rows.
    DATA(lo_ixml) = cl_ixml=>create( ).
    DATA(lo_doc) = lo_ixml->create_document( ).
    DATA(lo_stream_factory) = lo_ixml->create_stream_factory( ).
    DATA(lv_xml) = `<sf:SMARTFORM xmlns="urn:sap-com:sdixml-ifr:2000"`
      && ` xmlns:sf="urn:sap-com:SmartForms:2000:internal-structure" sf:language="DE">`
      && `<sf:OBJ><sf:TEXT><T_TEXT><item><SPRAS>D</SPRAS><TXTYPE>F</TXTYPE>`
      && `<FORMNAME>ZUNIT</FORMNAME><INAME>MUSTER</INAME><VARI/>`
      && `<LINENR>000001</LINENR><TDFORMAT>C</TDFORMAT>`
      && `<TDLINE>Example</TDLINE></item></T_TEXT></sf:TEXT></sf:OBJ></sf:SMARTFORM>`.
    DATA(lo_parser) = lo_ixml->create_parser(
      stream_factory = lo_stream_factory
      istream        = lo_stream_factory->create_istream_string( string = lv_xml )
      document       = lo_doc ).

    lo_parser->set_normalizing( abap_false ).
    lo_parser->add_preserve_space_element( ).
    cl_abap_unit_assert=>assert_equals( exp = 0 act = lo_parser->parse( ) ).
    DATA(lt_rows) = mo_cut->ssf_read_text_rows(
      iv_name     = 'ZUNIT'
      io_document = lo_doc ).

    cl_abap_unit_assert=>assert_equals( exp = 1 act = lines( lt_rows ) ).
    cl_abap_unit_assert=>assert_equals( exp = 'Example' act = lt_rows[ 1 ]-tdline ).
  ENDMETHOD.

  METHOD sets_upload_language_ns.
    DATA(lo_ixml) = cl_ixml=>create( ).
    DATA(lo_doc) = lo_ixml->create_document( ).
    DATA(lo_root) = lo_doc->create_element_ns(
      name   = 'SMARTFORM'
      prefix = 'sf'
      uri    = 'urn:sap-com:SmartForms:2000:internal-structure' ).
    lo_root->set_attribute_ns(
      name   = 'language'
      prefix = 'sf'
      uri    = 'urn:sap-com:SmartForms:2000:internal-structure'
      value  = 'DE' ).

    DATA(lv_language) = mo_cut->ssf_set_upload_language(
      io_form     = lo_root
      iv_language = 'EN' ).

    cl_abap_unit_assert=>assert_equals( exp = 'EN' act = lv_language ).
    cl_abap_unit_assert=>assert_equals(
      exp = 'EN'
      act = lo_root->get_attribute( name = 'language' namespace = 'sf' ) ).
  ENDMETHOD.

  METHOD accepts_exact_persisted_rows.
    DATA(lt_expected) = VALUE zcl_vsp_form_service=>ty_ssf_text_rows(
      ( spras = 'D' txtype = 'F' formname = 'ZUNIT' iname = 'MUSTER'
        linenr = '000001' tdformat = 'C' tdline = '<TI>Example</>' )
      ( spras = 'D' txtype = 'F' formname = 'ZUNIT' iname = 'MUSTER'
        linenr = '000002' tdformat = 'C' tdline = space ) ).

    cl_abap_unit_assert=>assert_true(
      act = mo_cut->ssf_text_rows_preserved(
        it_expected = lt_expected
        it_actual   = lt_expected ) ).
  ENDMETHOD.

  METHOD rejects_missing_persisted_row.
    DATA(lt_expected) = VALUE zcl_vsp_form_service=>ty_ssf_text_rows(
      ( spras = 'D' txtype = 'F' formname = 'ZUNIT' iname = 'MUSTER'
        linenr = '000001' tdformat = 'C' tdline = 'Expected' ) ).
    DATA(lt_actual) = VALUE zcl_vsp_form_service=>ty_ssf_text_rows( ).

    cl_abap_unit_assert=>assert_false(
      act = mo_cut->ssf_text_rows_preserved(
        it_expected = lt_expected
        it_actual   = lt_actual ) ).
  ENDMETHOD.

  METHOD rejects_changed_format.
    DATA(lt_expected) = VALUE zcl_vsp_form_service=>ty_ssf_text_rows(
      ( spras = 'D' txtype = 'F' formname = 'ZUNIT' iname = 'MUSTER'
        linenr = '000001' tdformat = 'C' tdline = 'Line' ) ).
    DATA(lt_actual) = VALUE zcl_vsp_form_service=>ty_ssf_text_rows(
      ( spras = 'D' txtype = 'F' formname = 'ZUNIT' iname = 'MUSTER'
        linenr = '000001' tdformat = '*' tdline = 'Line' ) ).

    cl_abap_unit_assert=>assert_false(
      act = mo_cut->ssf_text_rows_preserved(
        it_expected = lt_expected
        it_actual   = lt_actual ) ).
  ENDMETHOD.

  METHOD rejects_changed_line.
    DATA(lt_expected) = VALUE zcl_vsp_form_service=>ty_ssf_text_rows(
      ( spras = 'D' txtype = 'F' formname = 'ZUNIT' iname = 'MUSTER'
        linenr = '000001' tdformat = 'C' tdline = 'Expected' ) ).
    DATA(lt_actual) = VALUE zcl_vsp_form_service=>ty_ssf_text_rows(
      ( spras = 'D' txtype = 'F' formname = 'ZUNIT' iname = 'MUSTER'
        linenr = '000001' tdformat = 'C' tdline = 'Changed' ) ).

    cl_abap_unit_assert=>assert_false(
      act = mo_cut->ssf_text_rows_preserved(
        it_expected = lt_expected
        it_actual   = lt_actual ) ).
  ENDMETHOD.
ENDCLASS.
