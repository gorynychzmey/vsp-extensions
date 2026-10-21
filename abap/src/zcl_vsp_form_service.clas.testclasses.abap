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
